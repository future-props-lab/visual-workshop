package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"sync"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assetapi"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"github.com/google/uuid"
)

// ProjectCopies duplicates one project's design scope: structure and input
// materials are copied, generated results, approvals, tasks and review runs are not.
type ProjectCopies struct {
	Projects *Projects
	Files    *ProjectFiles
	mu       sync.Mutex
}

const designCopyScope = "design-v1"

type copySettingRow struct {
	ID, Kind, Title, Design string
	CardID                  sql.NullString
}

type copySceneRow struct {
	ID, Title string
	Format    int64
	Document  string
	Source    sql.NullString
}

type copyAcceptance struct {
	Draft            json.RawMessage
	PublishedVersion int64
	Versions         []copyAcceptanceVersion
	Bindings         []copyAcceptanceBinding
	Present          bool
}

type copyAcceptanceVersion struct {
	ID       string
	Version  int64
	Document json.RawMessage
}

type copyAcceptanceBinding struct {
	NodeID   string
	SchemeID sql.NullString
}

type copyCreation struct {
	Scenes, Objects json.RawMessage
	Present         bool
}

type copySource struct {
	Canvas     project.Canvas
	Script     json.RawMessage
	ScriptRev  int64
	Settings   []copySettingRow
	Creation   copyCreation
	Scenes     []copySceneRow
	Storyboard json.RawMessage
	Acceptance copyAcceptance
}

func copyError(code, message string) error {
	return fault.New(409, code, message)
}

func (s *ProjectCopies) check(ctx context.Context, owner, source, request string) error {
	if s == nil || s.Projects == nil || s.Projects.db == nil || s.Files == nil || s.Files.DB == nil || s.Projects.References == nil {
		return fault.New(503, "project_copy_unavailable", "项目复制组件尚未连接")
	}
	if owner == "" || source == "" || request == "" || len(request) > 36 {
		return fault.New(422, "validation_error", "项目复制请求无效")
	}
	return nil
}

// Copy is idempotent for one owner/request pair; a retry resumes the same copy.
func (s *ProjectCopies) Copy(ctx context.Context, owner, source, request string, fresh func(context.Context) error) (project.Project, []project.CopyWarning, error) {
	if err := s.check(ctx, owner, source, request); err != nil {
		return project.Project{}, nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if fresh == nil {
		fresh = func(context.Context) error { return nil }
	}
	if err := fresh(ctx); err != nil {
		return project.Project{}, nil, err
	}
	copyID := uuid.NewSHA1(uuid.NameSpaceURL, []byte("visual-project-copy\x00"+owner+"\x00"+request)).String()
	var receiptSource, receiptCopy, scope string
	err := s.Projects.db.QueryRowContext(ctx, `SELECT source_project_id,batch_id,copy_scope FROM visual_project_copies WHERE owner_user_id=? AND request_id=?`, owner, request).Scan(&receiptSource, &receiptCopy, &scope)
	switch {
	case err == nil && receiptSource != source:
		return project.Project{}, nil, copyError("copy_request_conflict", "复制请求已用于其他项目")
	case err == nil && scope == designCopyScope:
		value, loadErr := s.Projects.Get(ctx, owner, receiptCopy)
		if loadErr != nil {
			return project.Project{}, nil, copyError("copy_not_available", "此前完成的副本已不存在，请重新复制")
		}
		return value, nil, nil
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return project.Project{}, nil, err
	}
	if err == nil {
		// A pending or legacy full-copy receipt cannot publish here; take it over
		// and freeze this attempt as a design copy.
		if _, err := s.Projects.db.ExecContext(ctx, `UPDATE visual_project_copies SET batch_id=?,copy_scope='pending' WHERE owner_user_id=? AND request_id=?`, copyID, owner, request); err != nil {
			return project.Project{}, nil, err
		}
	} else if _, err := s.Projects.db.ExecContext(ctx, `INSERT INTO visual_project_copies(owner_user_id,request_id,source_project_id,batch_id,copy_scope) VALUES(?,?,?,?,'pending')`, owner, request, source, copyID); err != nil {
		return project.Project{}, nil, err
	}
	if err := s.ensureProject(ctx, owner, source, copyID); err != nil {
		return project.Project{}, nil, err
	}
	value, err := s.readSource(ctx, owner, source)
	if err != nil {
		return project.Project{}, nil, err
	}
	// The project's reference set must exist before project uploads are allowed;
	// it starts empty and the copied materials advance it once.
	initial, err := s.Projects.References.Prepare(ctx, owner, assets.ReferenceChange{
		RequestID: uuid.NewString(), Kind: "canvas", ResourceID: copyID, Expected: -1, Assets: []string{},
	})
	if err != nil {
		return project.Project{}, nil, err
	}
	folders, err := s.copyFolders(ctx, owner, source, copyID, request)
	if err != nil {
		s.Projects.abort(initial)
		return project.Project{}, nil, err
	}
	design, mapping, err := s.copyAssets(ctx, owner, source, request, copyID, folders, value, fresh)
	if err != nil {
		s.Projects.abort(initial)
		return project.Project{}, nil, err
	}
	now := stamp()
	settingIDs := map[string]string{}
	sceneIDs := map[string]string{}
	for _, row := range value.Settings {
		settingIDs[row.ID] = uuid.NewString()
	}
	for _, row := range value.Scenes {
		sceneIDs[row.ID] = uuid.NewString()
	}
	script := project.RemapScriptSettings(value.Script, settingIDs)
	linksScenes, linksObjects := project.RemapCreationLinks(value.Creation.Scenes, value.Creation.Objects, sceneIDs)
	storyboard := project.RemapStoryboard(value.Storyboard, sceneIDs)
	acceptanceDraft := project.RemapAcceptanceDocument(value.Acceptance.Draft, mapping)

	prepared, err := s.Projects.References.Prepare(ctx, owner, assets.ReferenceChange{
		RequestID: uuid.NewString(), Kind: "canvas", ResourceID: copyID, Expected: 0, Assets: design.Assets,
	})
	if err != nil {
		s.Projects.abort(initial)
		return project.Project{}, nil, err
	}
	abort := func() {
		s.Projects.abort(prepared)
		s.Projects.abort(initial)
	}
	tx, err := s.Projects.db.BeginTx(ctx, nil)
	if err != nil {
		abort()
		return project.Project{}, nil, err
	}
	fail := func(cause error) (project.Project, []project.CopyWarning, error) {
		tx.Rollback()
		abort()
		return project.Project{}, nil, cause
	}
	if _, err := tx.ExecContext(ctx, `UPDATE visual_canvas_documents SET nodes=?,edges=?,categories=?,groups=?,project_card_ids=?,revision=0,updated_at=? WHERE project_id=?`, string(design.Nodes), string(design.Edges), string(value.Canvas.Categories), string(value.Canvas.Groups), string(mustJSON(value.Canvas.Cards)), now, copyID); err != nil {
		return fail(err)
	}
	if value.Script != nil {
		if _, err := tx.ExecContext(ctx, `INSERT INTO visual_scripts(project_id,episodes,revision) VALUES(?,?,?)`, copyID, string(script), value.ScriptRev); err != nil {
			return fail(err)
		}
	}
	for _, row := range value.Settings {
		if _, err := tx.ExecContext(ctx, `INSERT INTO visual_project_settings(id,project_id,kind,title,design,card_id,revision) VALUES(?,?,?,?,?,?,0)`, settingIDs[row.ID], copyID, row.Kind, row.Title, row.Design, row.CardID); err != nil {
			return fail(err)
		}
	}
	if value.Creation.Present {
		if _, err := tx.ExecContext(ctx, `INSERT INTO visual_creation_links(project_id,scenes,objects,revision) VALUES(?,?,?,0)`, copyID, string(linksScenes), string(linksObjects)); err != nil {
			return fail(err)
		}
	}
	for _, row := range value.Scenes {
		document := project.RemapSceneModels(json.RawMessage(row.Document), mapping)
		if _, err := tx.ExecContext(ctx, `INSERT INTO visual_previs_scenes(id,project_id,title,format_version,document,revision,created_at,updated_at,script_source) VALUES(?,?,?,?,?,0,?,?,?)`, sceneIDs[row.ID], copyID, row.Title, row.Format, string(document), now, now, row.Source); err != nil {
			return fail(err)
		}
	}
	if value.Storyboard != nil {
		if _, err := tx.ExecContext(ctx, `INSERT INTO visual_storyboards(project_id,shots,revision) VALUES(?,?,0)`, copyID, string(storyboard)); err != nil {
			return fail(err)
		}
	}
	if value.Acceptance.Present {
		if err := writeCopyAcceptance(ctx, tx, owner, copyID, value.Acceptance, acceptanceDraft, mapping, now); err != nil {
			return fail(err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE visual_project_copies SET batch_id=?,copy_scope=? WHERE owner_user_id=? AND request_id=?`, copyID, designCopyScope, owner, request); err != nil {
		return fail(err)
	}
	if err := s.Projects.References.Record(ctx, tx, initial, 0, false); err != nil {
		return fail(err)
	}
	if err := s.Projects.References.Record(ctx, tx, prepared, 1, false); err != nil {
		return fail(err)
	}
	if err := tx.Commit(); err != nil {
		abort()
		return project.Project{}, nil, err
	}
	for _, request := range []string{initial.RequestID, prepared.RequestID} {
		if err := s.Projects.References.Deliver(ctx, owner, request); err != nil {
			return project.Project{}, nil, fault.New(503, "retention_unconfirmed", "副本已保存，素材引用仍待核对，请按原请求核对")
		}
	}
	created, err := s.Projects.Get(ctx, owner, copyID)
	if err != nil {
		return project.Project{}, nil, err
	}
	return created, design.Warnings, nil
}

func mustJSON(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage("[]")
	}
	return raw
}

func (s *ProjectCopies) ensureProject(ctx context.Context, owner, source, copyID string) error {
	var title, kind string
	err := s.Projects.db.QueryRowContext(ctx, `SELECT title,kind FROM visual_workshop_projects WHERE owner_user_id=? AND id=?`, owner, source).Scan(&title, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(404, "not_found", "项目不存在")
	}
	if err != nil {
		return err
	}
	var exists int
	if err := s.Projects.db.QueryRowContext(ctx, `SELECT count(*) FROM visual_workshop_projects WHERE owner_user_id=? AND id=?`, owner, copyID).Scan(&exists); err != nil {
		return err
	}
	if exists > 0 {
		return nil
	}
	now := stamp()
	return sqlite.Transaction(ctx, s.Projects.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO visual_workshop_projects(id,owner_user_id,title,kind,status,is_official,revision,created_at,updated_at) VALUES(?,?,?,?,'draft',0,0,?,?)`, copyID, owner, project.CopyTitle(title), kind, now, now); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO visual_canvas_documents(project_id,nodes,edges,categories,groups,project_card_ids,revision,updated_at) VALUES(?,'[]','[]','[]','[]','[]',0,?)`, copyID, now)
		return err
	})
}

func (s *ProjectCopies) readSource(ctx context.Context, owner, source string) (copySource, error) {
	var out copySource
	canvas, err := s.Projects.Canvas(ctx, owner, source)
	if err != nil {
		return out, err
	}
	out.Canvas = canvas
	tx, err := s.Projects.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var script string
	if err := tx.QueryRowContext(ctx, `SELECT episodes,revision FROM visual_scripts WHERE project_id=?`, source).Scan(&script, &out.ScriptRev); err == nil {
		out.Script = json.RawMessage(script)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,kind,title,design,card_id FROM visual_project_settings WHERE project_id=? ORDER BY id`, source)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var row copySettingRow
		if err := rows.Scan(&row.ID, &row.Kind, &row.Title, &row.Design, &row.CardID); err != nil {
			rows.Close()
			return out, err
		}
		out.Settings = append(out.Settings, row)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	var scenes, objects string
	if err := tx.QueryRowContext(ctx, `SELECT scenes,objects FROM visual_creation_links WHERE project_id=?`, source).Scan(&scenes, &objects); err == nil {
		out.Creation = copyCreation{Scenes: json.RawMessage(scenes), Objects: json.RawMessage(objects), Present: true}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	sceneRows, err := tx.QueryContext(ctx, `SELECT id,title,format_version,document,script_source FROM visual_previs_scenes WHERE project_id=? ORDER BY created_at,id`, source)
	if err != nil {
		return out, err
	}
	for sceneRows.Next() {
		var row copySceneRow
		if err := sceneRows.Scan(&row.ID, &row.Title, &row.Format, &row.Document, &row.Source); err != nil {
			sceneRows.Close()
			return out, err
		}
		out.Scenes = append(out.Scenes, row)
	}
	sceneRows.Close()
	if err := sceneRows.Err(); err != nil {
		return out, err
	}
	var shots string
	if err := tx.QueryRowContext(ctx, `SELECT shots FROM visual_storyboards WHERE project_id=?`, source).Scan(&shots); err == nil {
		out.Storyboard = json.RawMessage(shots)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	out.Acceptance, err = readCopyAcceptance(ctx, tx, owner, source)
	return out, err
}

func readCopyAcceptance(ctx context.Context, tx *sql.Tx, owner, source string) (copyAcceptance, error) {
	var out copyAcceptance
	var draft string
	var published sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT draft,published_version FROM visual_acceptance_standards WHERE project_id=? AND owner_user_id=?`, source, owner).Scan(&draft, &published)
	if err == nil {
		out.Draft = json.RawMessage(draft)
		out.PublishedVersion = published.Int64
		out.Present = true
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,version,document FROM visual_acceptance_standard_versions WHERE project_id=? AND owner_user_id=? ORDER BY version`, source, owner)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var row copyAcceptanceVersion
		var document string
		if err := rows.Scan(&row.ID, &row.Version, &document); err != nil {
			rows.Close()
			return out, err
		}
		row.Document = json.RawMessage(document)
		out.Versions = append(out.Versions, row)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	bindings, err := tx.QueryContext(ctx, `SELECT node_id,scheme_id FROM visual_node_acceptance_bindings WHERE project_id=? AND owner_user_id=? ORDER BY node_id`, source, owner)
	if err != nil {
		return out, err
	}
	for bindings.Next() {
		var row copyAcceptanceBinding
		if err := bindings.Scan(&row.NodeID, &row.SchemeID); err != nil {
			bindings.Close()
			return out, err
		}
		out.Bindings = append(out.Bindings, row)
	}
	bindings.Close()
	if err := bindings.Err(); err != nil {
		return out, err
	}
	if len(out.Versions) > 0 || len(out.Bindings) > 0 {
		out.Present = true
		if out.Draft == nil {
			// The snapshot export of a standard-less project carries an empty
			// historical standard so bindings and versions still travel.
			out.Draft = json.RawMessage(`{"title":"历史标准","criteria":[],"node_ids":[]}`)
		}
	}
	return out, nil
}

func writeCopyAcceptance(ctx context.Context, tx *sql.Tx, owner, copyID string, value copyAcceptance, draft json.RawMessage, mapping map[string]string, now string) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO visual_acceptance_standards(project_id,owner_user_id,draft,published_version,required,revision) VALUES(?,?,?,?,0,0)`, copyID, owner, string(draft), value.PublishedVersion); err != nil {
		return err
	}
	for _, row := range value.Versions {
		id := uuid.NewString()
		document := project.RemapAcceptanceDocument(row.Document, mapping)
		if _, err := tx.ExecContext(ctx, `INSERT INTO visual_acceptance_standard_versions(id,owner_user_id,project_id,version,document,created_at) VALUES(?,?,?,?,?,?)`, id, owner, copyID, row.Version, string(document), now); err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, asset := range project.AcceptanceAssets(document) {
			if seen[asset] {
				continue
			}
			seen[asset] = true
			if _, err := tx.ExecContext(ctx, `INSERT INTO visual_acceptance_asset_references(owner_id,asset_id,project_id) VALUES(?,?,?)`, id, asset, copyID); err != nil {
				return err
			}
		}
	}
	for _, row := range value.Bindings {
		if _, err := tx.ExecContext(ctx, `INSERT INTO visual_node_acceptance_bindings(id,owner_user_id,project_id,node_id,scheme_id,revision) VALUES(?,?,?,?,?,0)`, uuid.NewString(), owner, copyID, row.NodeID, row.SchemeID); err != nil {
			return err
		}
	}
	return nil
}

type copyDesign struct {
	Nodes, Edges json.RawMessage
	Assets       []string
	Warnings     []project.CopyWarning
}

func (s *ProjectCopies) copyAssets(ctx context.Context, owner, source, request, copyID string, folders map[string]string, value copySource, fresh func(context.Context) error) (copyDesign, map[string]string, error) {
	var out copyDesign
	generatedNodes := map[string]bool{}
	generatedAssets := map[string]bool{}
	rows, err := s.Projects.db.QueryContext(ctx, `SELECT DISTINCT node_id FROM visual_node_outputs WHERE project_id=? AND source IN ('generated','composition')`, source)
	if err != nil {
		return out, nil, err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return out, nil, err
		}
		generatedNodes[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, nil, err
	}
	rows, err = s.Projects.db.QueryContext(ctx, `SELECT DISTINCT result_asset_id FROM visual_generation_tasks WHERE project_id=? AND owner_user_id=? AND result_asset_id IS NOT NULL`, source, owner)
	if err != nil {
		return out, nil, err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return out, nil, err
		}
		generatedAssets[id] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, nil, err
	}
	canvas, err := project.DesignCanvas(value.Canvas.Nodes, value.Canvas.Edges, generatedNodes, generatedAssets)
	if err != nil {
		return out, nil, err
	}
	used := map[string]bool{}
	for _, id := range canvas.Assets {
		used[id] = true
	}
	for _, scene := range value.Scenes {
		for _, id := range project.SceneAssets(json.RawMessage(scene.Document)) {
			used[id] = true
		}
	}
	for _, id := range project.AcceptanceAssets(value.Acceptance.Draft) {
		used[id] = true
	}
	for _, version := range value.Acceptance.Versions {
		for _, id := range project.AcceptanceAssets(version.Document) {
			used[id] = true
		}
	}
	ordered := make([]string, 0, len(used))
	for id := range used {
		ordered = append(ordered, id)
	}
	sort.Strings(ordered)
	mapping := map[string]string{}
	for _, id := range ordered {
		content, file, err := s.Files.Originals.Content(ctx, owner, id)
		if err != nil {
			return out, nil, copyError("copy_asset_unavailable", "项目引用的素材不可用，无法复制")
		}
		var folder *string
		if file.FolderID.Valid {
			if next, ok := folders[file.FolderID.String]; ok {
				folder = &next
			}
		}
		copied, err := s.Files.UploadProject(ctx, owner, copyID, assetapi.ProjectUpload{
			RequestID:   uuid.NewSHA1(uuid.NameSpaceURL, []byte("visual-project-copy-asset\x00"+owner+"\x00"+request+"\x00"+id)).String(),
			Filename:    file.OriginalFilename,
			MIME:        file.MIMEType,
			DisplayName: file.DisplayName,
			FolderID:    folder,
			Source:      content,
			ByteSize:    file.ByteSize,
			MaxBytes:    file.ByteSize,
		}, fresh)
		content.Close()
		if err != nil {
			return out, nil, err
		}
		mapping[id] = copied.ID
	}
	nodes, edges, err := project.RemapCanvasAssets(canvas.Nodes, canvas.Edges, mapping)
	if err != nil {
		return out, nil, err
	}
	out.Nodes, out.Edges, out.Warnings = nodes, edges, canvas.Warnings
	out.Assets = make([]string, 0, len(mapping))
	for _, id := range ordered {
		out.Assets = append(out.Assets, mapping[id])
	}
	sort.Strings(out.Assets)
	return out, mapping, nil
}

func (s *ProjectCopies) copyFolders(ctx context.Context, owner, source, copyID, request string) (map[string]string, error) {
	type folderRow struct {
		ID, Name string
		Parent   sql.NullString
	}
	rows, err := s.Files.DB.QueryContext(ctx, `SELECT id,parent_id,name FROM visual_asset_folders WHERE owner_user_id=? AND project_id=?`, owner, source)
	if err != nil {
		return nil, err
	}
	pending := map[string]folderRow{}
	order := []string{}
	for rows.Next() {
		var row folderRow
		if err := rows.Scan(&row.ID, &row.Parent, &row.Name); err != nil {
			rows.Close()
			return nil, err
		}
		pending[row.ID] = row
		order = append(order, row.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	mapping := map[string]string{}
	for len(pending) > 0 {
		progress := false
		for _, id := range order {
			row, ok := pending[id]
			if !ok {
				continue
			}
			var parent any
			if row.Parent.Valid {
				next, ready := mapping[row.Parent.String]
				if !ready {
					continue
				}
				parent = next
			}
			next := uuid.NewSHA1(uuid.NameSpaceURL, []byte("visual-project-copy-folder\x00"+owner+"\x00"+request+"\x00"+row.ID)).String()
			now := stamp()
			if _, err := s.Files.DB.ExecContext(ctx, `INSERT OR IGNORE INTO visual_asset_folders(id,owner_user_id,project_id,parent_id,name,revision,created_at,updated_at) VALUES(?,?,?,?,?,0,?,?)`, next, owner, copyID, parent, row.Name, now, now); err != nil {
				return nil, err
			}
			mapping[row.ID] = next
			delete(pending, id)
			progress = true
		}
		if !progress {
			return nil, copyError("copy_folder_cycle", "项目素材文件夹结构无效，无法复制")
		}
	}
	return mapping, nil
}
