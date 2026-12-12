package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

type Projects struct {
	replicaWrites operations.ProjectWrites
	db            *sql.DB
	References    *retention.Source
	CardFiles     interface {
		Describe(context.Context, string, string) (assets.Asset, error)
	}
}

func NewProjects(db *sql.DB, refs *retention.Source) *Projects {
	return &Projects{db: db, References: refs}
}

type query interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}
type scanner interface{ Scan(...any) error }

const columns = "id,title,kind,status,is_official,revision,CAST(created_at AS TEXT),CAST(updated_at AS TEXT)"

func stamp() string {
	return time.Now().UTC().Truncate(time.Microsecond).Format("2006-01-02T15:04:05.000000Z")
}
func timestamp(value string) string {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999", "2006-01-02 15:04:05.999999999-07:00"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC().Format("2006-01-02T15:04:05.000000Z")
		}
	}
	return value
}
func scan(row scanner) (project.Project, error) {
	var out project.Project
	err := row.Scan(&out.ID, &out.Title, &out.Kind, &out.Status, &out.Official, &out.Revision, &out.Created, &out.Updated)
	if err == sql.ErrNoRows {
		return out, fault.New(404, "not_found", "项目不存在")
	}
	out.Created = timestamp(out.Created)
	out.Updated = timestamp(out.Updated)
	return out, err
}
func load(ctx context.Context, q query, owner, id string) (project.Project, error) {
	return scan(q.QueryRowContext(ctx, "SELECT "+columns+" FROM visual_workshop_projects WHERE owner_user_id=? AND id=?", owner, id))
}
func (s *Projects) Get(ctx context.Context, owner, id string) (project.Project, error) {
	return load(ctx, s.db, owner, id)
}
func (s *Projects) List(ctx context.Context, owner string) ([]project.Project, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+columns+" FROM visual_workshop_projects WHERE owner_user_id=? ORDER BY updated_at DESC,created_at DESC,id", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []project.Project{}
	for rows.Next() {
		row, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for i, p := range out {
		out[i], err = s.withPreview(ctx, owner, p)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
func (s *Projects) Canvas(ctx context.Context, owner, id string) (project.Canvas, error) {
	return loadCanvas(ctx, s.db, owner, id)
}
func loadCanvas(ctx context.Context, q query, owner, id string) (project.Canvas, error) {
	var out project.Canvas
	var nodes, edges, categories, groups, cards string
	err := q.QueryRowContext(ctx, `SELECT c.project_id,c.nodes,c.edges,c.categories,c.groups,c.project_card_ids,c.revision,CAST(c.updated_at AS TEXT) FROM visual_canvas_documents c JOIN visual_workshop_projects p ON p.id=c.project_id WHERE p.owner_user_id=? AND p.id=?`, owner, id).Scan(&out.ProjectID, &nodes, &edges, &categories, &groups, &cards, &out.Revision, &out.Updated)
	if err == sql.ErrNoRows {
		return out, fault.New(404, "canvas_not_found", "项目画布不存在")
	}
	if err != nil {
		return out, err
	}
	for _, value := range []string{nodes, edges, categories, groups, cards} {
		var list []json.RawMessage
		if err := json.Unmarshal([]byte(value), &list); err != nil {
			return out, err
		}
	}
	out.Nodes = json.RawMessage(nodes)
	out.Edges = json.RawMessage(edges)
	out.Categories = json.RawMessage(categories)
	out.Groups = json.RawMessage(groups)
	out.Cards = []string{}
	if err := json.Unmarshal([]byte(cards), &out.Cards); err != nil {
		return out, err
	}
	var categoryList []json.RawMessage
	json.Unmarshal(out.Categories, &categoryList)
	if len(categoryList) == 0 {
		out.Categories = project.DefaultCategories()
	}
	out.Updated = timestamp(out.Updated)
	return out, nil
}
func replay(ctx context.Context, q operations.Query, scope operations.Scope) (project.Project, bool, error) {
	raw, found, err := operations.Lookup(ctx, q, scope)
	var out project.Project
	if err != nil || !found {
		return out, found, err
	}
	// The visual receipt scope is shared with canvas and material operations.
	// Consult the project tombstone without erasing those other outcomes.
	var removed bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM visual_native_project_removals WHERE owner_user_id=? AND project_id=?)`, scope.Owner, scope.Resource).Scan(&removed); err != nil {
		return project.Project{}, true, err
	}
	if removed {
		return project.Project{}, true, fault.New(410, "project_deleted", "此创建操作对应的项目已删除")
	}
	if json.Unmarshal(raw, &out) != nil || out.ID != scope.Resource {
		return project.Project{}, true, errors.New("项目创建回执身份无效")
	}
	return out, true, nil
}
func (s *Projects) abort(prepared retention.Prepared) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if s.References.AbortAfterRollback(ctx, prepared) == nil {
		_ = s.References.Deliver(ctx, prepared.Owner, prepared.RequestID)
	}
}

func insertProjectWithCanvas(ctx context.Context, tx *sql.Tx, owner, id, title, kind, status, now string) error {
	if err := operations.RequireProjectInsert(tx.ExecContext(ctx, `INSERT INTO visual_workshop_projects(id,owner_user_id,title,kind,status,is_official,revision,created_at,updated_at) VALUES(?,?,?,?,?,0,0,?,?)`, id, owner, title, kind, status, now, now)); err != nil {
		return err
	}
	return operations.RequireProjectInsert(tx.ExecContext(ctx, `INSERT INTO visual_canvas_documents(project_id,nodes,edges,categories,groups,project_card_ids,revision,updated_at) VALUES(?,'[]','[]','[]','[]','[]',0,?)`, id, now))
}

func (s *Projects) ensureReplica(ctx context.Context, owner, id, title, kind, status string, fresh func(context.Context) error) error {
	return sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if err := fresh(ctx); err != nil {
			return err
		}
		var revision sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT c.revision FROM visual_workshop_projects p LEFT JOIN visual_canvas_documents c ON c.project_id=p.id WHERE p.owner_user_id=? AND p.id=?`, owner, id).Scan(&revision)
		if errors.Is(err, sql.ErrNoRows) {
			return insertProjectWithCanvas(ctx, tx, owner, id, title, kind, status, stamp())
		}
		if err != nil {
			return err
		}
		if !revision.Valid || revision.Int64 != 0 {
			return fault.New(409, "revision_conflict", "副本画布已变化，无法继续原操作")
		}
		return nil
	})
}

func (s *Projects) prepareNewCanvas(ctx context.Context, owner, id string, originals []string) (retention.Prepared, error) {
	return s.References.Prepare(ctx, owner, assets.ReferenceChange{
		RequestID: uuid.NewString(), Kind: "canvas", ResourceID: id, Expected: -1, Assets: originals,
	})
}

// Copies and imports need an upload scope before the original IDs are known.
// Release the provisional intent without publishing a canvas revision. Only
// the complete set of originals is committed at the new canvas revision zero.
func (s *Projects) prepareCanvasUploads(ctx context.Context, owner, id string) error {
	empty, err := s.prepareNewCanvas(ctx, owner, id, []string{})
	if err != nil {
		return err
	}
	if err := s.References.AbortAfterRollback(ctx, empty); err != nil {
		return err
	}
	return s.References.Deliver(ctx, owner, empty.RequestID)
}

func (s *Projects) Create(ctx context.Context, owner, request string, input project.CreateInput, fresh func(context.Context) error) (project.Project, error) {
	if fresh == nil {
		return project.Project{}, fault.New(503, "project_authorization_unavailable", "项目创建授权不可用")
	}
	raw, err := jsonio.PythonJSONCompact(input)
	if err != nil {
		return project.Project{}, err
	}
	sum := sha256.Sum256(raw)
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte("visual-project\x00"+owner+"\x00"+request)).String()
	scope := operations.Scope{Owner: owner, Kind: "visual", Resource: id, Request: request, Fingerprint: hex.EncodeToString(sum[:])}
	receipt := operations.AuthorizedReplay(ctx, scope, fresh, replay)
	if saved, found, err := receipt(s.db); found || err != nil {
		return saved, err
	}
	if err := operations.Reserve(ctx, s.db, scope); err != nil {
		return project.Project{}, err
	}
	prepared, err := s.prepareNewCanvas(ctx, owner, id, []string{})
	if err != nil {
		if saved, found, replayErr := receipt(s.db); found || replayErr != nil {
			return saved, replayErr
		}
		return project.Project{}, err
	}
	if err := fresh(ctx); err != nil {
		s.abort(prepared)
		return project.Project{}, err
	}
	var result project.Project
	created := false
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if saved, found, err := receipt(tx); found || err != nil {
			result = saved
			return err
		}
		now := stamp()
		if err := insertProjectWithCanvas(ctx, tx, owner, id, input.Title, input.Kind, "draft", now); err != nil {
			return err
		}
		if err := s.References.Record(ctx, tx, prepared, 0, false); err != nil {
			return err
		}
		result = project.Project{ID: id, Title: input.Title, Kind: input.Kind, Status: "draft", Created: now, Updated: now}
		if err := operations.Record(ctx, tx, scope, result); err != nil {
			return err
		}
		if err := fresh(ctx); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err != nil {
		s.References.AbortOnError(err, prepared)
		return project.Project{}, err
	}
	if !created {
		s.abort(prepared)
		return result, nil
	}
	if err := s.References.Deliver(ctx, owner, prepared.RequestID); err != nil {
		return result, fault.New(503, "retention_unconfirmed", "项目已保存，素材引用仍待核对，请读取原请求")
	}
	return result, nil
}

func (s *Projects) Patch(ctx context.Context, owner, id string, input project.PatchInput, fresh func(context.Context) error) (project.Project, error) {
	var out project.Project
	if fresh == nil {
		return out, fault.New(503, "project_authorization_unavailable", "项目修改授权不可用")
	}
	err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if err := fresh(ctx); err != nil {
			return err
		}
		current, err := load(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		expected := int64(*input.Expected)
		if current.Revision != expected {
			return fault.Revision(expected, current.Revision, current)
		}
		if input.Title != nil {
			current.Title = *input.Title
		}
		if input.Kind != nil {
			current.Kind = *input.Kind
		}
		if input.Status != nil {
			current.Status = *input.Status
		}
		current.Revision++
		current.Updated = stamp()
		if err := operations.RequireProjectUpdate(tx.ExecContext(ctx, "UPDATE visual_workshop_projects SET title=?,kind=?,status=?,revision=?,updated_at=? WHERE owner_user_id=? AND id=? AND revision=?", current.Title, current.Kind, current.Status, current.Revision, current.Updated, owner, id, expected)); err != nil {
			return err
		}
		if err := fresh(ctx); err != nil {
			return err
		}
		out = current
		return nil
	})
	return out, err
}
