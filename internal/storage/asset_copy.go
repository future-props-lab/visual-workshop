package storage

import (
	"context"
	"database/sql"
	"errors"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/google/uuid"
)

type LibraryImportInput struct {
	SourceProjectID string            `json:"source_project_id"`
	AssetIDs        []string          `json:"asset_ids"`
	FolderID        *string           `json:"folder_id"`
	DisplayNames    map[string]string `json:"display_names,omitempty"`
}

func (in LibraryImportInput) validate(request string) error {
	if !projectUploadID.MatchString(request) || in.SourceProjectID == "" {
		return fault.New(422, "validation_error", "需要有效的来源项目和操作编号")
	}
	selected, err := selectedAssets(in.AssetIDs)
	if err != nil {
		return err
	}
	for id, name := range in.DisplayNames {
		if !selected[id] || textutil.Trim(name) == "" || utf8.RuneCountInString(name) > 255 {
			return fault.New(422, "validation_error", "请只为所选素材指定有效的名称")
		}
	}
	return nil
}

func (op assetCopyOperation) checkPlacement(ctx context.Context, q query) error {
	owner, in := op.owner, op.input
	if err := projectWritable(ctx, q, owner, in.SourceProjectID); err != nil {
		return err
	}
	if op.targetProject != "" {
		return projectWritable(ctx, q, owner, op.targetProject)
	}
	if in.FolderID == nil {
		return nil
	}
	var project sql.NullString
	err := q.QueryRowContext(ctx, "SELECT project_id FROM visual_asset_folders WHERE owner_user_id=? AND id=?", owner, *in.FolderID).Scan(&project)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(404, "not_found", "文件夹不存在")
	}
	if err != nil {
		return err
	}
	if project.Valid {
		return fault.New(409, "scope_mismatch", "项目素材只能复制到总文件库目录")
	}
	return nil
}

func (s ProjectAssetLinks) ImportToLibrary(ctx context.Context, owner, request string, in LibraryImportInput, fresh func(context.Context) error) ([]assets.File, error) {
	return s.copyOriginals(ctx, owner, "", request, in, fresh)
}

func (s ProjectAssetLinks) checkCopy(ctx context.Context, op assetCopyOperation, fresh func(context.Context) error) error {
	if err := s.check(ctx, op.owner, op.input.SourceProjectID, fresh); err != nil {
		return err
	}
	if op.targetProject != "" {
		return s.check(ctx, op.owner, op.targetProject, fresh)
	}
	return nil
}

// A project source is copied to independent originals, either in the library
// or in another project. One transaction publishes all rows and their receipt.
func (s ProjectAssetLinks) copyOriginals(ctx context.Context, owner, targetProject, request string, in LibraryImportInput, fresh func(context.Context) error) (out []assets.File, problem error) {
	if err := in.validate(request); err != nil {
		return nil, err
	}
	op := assetCopyOperation{owner: owner, targetProject: targetProject, input: in,
		id: uuid.NewSHA1(uuid.NameSpaceURL, []byte("visual-asset-copy-v1\x00"+owner+"\x00"+request)).String(),
	}
	if err := s.checkCopy(ctx, op, fresh); err != nil {
		return nil, err
	}
	if err := op.checkPlacement(ctx, s.DB); err != nil {
		return nil, err
	}
	prior, err := op.lookup(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	if prior != nil {
		return s.replayAssetCopy(ctx, op, prior, fresh)
	}

	originals, err := s.importSources(ctx, owner, in.SourceProjectID, in.AssetIDs)
	if err != nil {
		return nil, err
	}
	var batch assetCopyBatch
	defer func() {
		if err := batch.finish(ctx); err != nil {
			problem = errors.Join(problem, err)
			out = nil
		}
	}()
	for _, source := range originals {
		if err = fresh(ctx); err != nil {
			return nil, err
		}
		item, err := op.prepare(ctx, s.Files.Originals, source)
		if item.lease != nil {
			batch.files = append(batch.files, item)
		}
		if err != nil {
			return nil, err
		}
	}
	if err = s.checkCopy(ctx, op, fresh); err != nil {
		return nil, err
	}
	prior, err = batch.publish(ctx, s.DB, op, fresh)
	if err != nil {
		return nil, err
	}
	if prior != nil {
		return s.replayAssetCopy(ctx, op, prior, fresh)
	}
	if err = fresh(ctx); err != nil {
		return nil, err
	}
	for _, item := range batch.files {
		out = append(out, item.target.File())
	}
	return out, nil
}

type stagedAssetCopy struct {
	source, target assets.Asset
	lease          *assets.PreparedOriginal
	sha            string
}

func (op assetCopyOperation) prepare(ctx context.Context, store *assets.Store, source assets.Asset) (stagedAssetCopy, error) {
	var item stagedAssetCopy
	if source.ByteSize <= 0 || source.ByteSize > 200<<20 {
		return item, fault.New(413, "file_too_large", "文件为空或超过大小限制")
	}
	file, current, err := store.Content(ctx, op.owner, source.ID)
	if err != nil {
		return item, err
	}
	defer file.Close()
	if current != source {
		return item, assetCopyConflict()
	}
	item.source = source
	item.sha, err = projectUploadSHA(ctx, file, source.ByteSize)
	if err != nil {
		return item, err
	}
	placement := assets.Asset{}
	if op.targetProject != "" {
		placement.ProjectID = sql.NullString{String: op.targetProject, Valid: true}
	}
	if op.input.FolderID != nil {
		placement.FolderID = sql.NullString{String: *op.input.FolderID, Valid: true}
	}
	item.lease, err = store.PrepareOriginal(ctx, assets.OriginalRequest{Owner: op.owner, RequestID: op.id, Filename: source.OriginalFilename, MIME: source.MIMEType, SHA256: item.sha, ByteSize: source.ByteSize, MaxBytes: source.ByteSize, Placement: placement}, file)
	if err != nil {
		return item, err
	}
	item.target = item.lease.Record()
	name := op.input.DisplayNames[source.ID]
	if name == "" {
		name = source.DisplayName
	}
	if textutil.Trim(name) == "" {
		name = source.OriginalFilename
	}
	item.target.DisplayName = referenceName(name, source.OriginalFilename)
	return item, nil
}
