package storage

import (
	"context"
	"os"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/visual-workshop/internal/coregeneration"
)

// GenerationOriginalReader is the public, current-scope Assets component. It
// does not expose another provider's database or a private original pathname.
type GenerationOriginalReader interface {
	DescribeSelectedOriginal(context.Context, string, string, assets.ReferenceChange, string) (assets.Description, error)
	ContentSelectedOriginal(context.Context, string, string, assets.ReferenceChange, string) (*os.File, assets.Description, error)
}

// GenerationOriginals implements the upload component's original port. Visual
// owns project existence and the registered generation policy; Core owns the
// current file-placement/link facts. Call outside any owning business SQL TX.
type GenerationOriginals struct {
	projects *Projects
	files    GenerationOriginalReader
}

func NewGenerationOriginals(projects *Projects, files GenerationOriginalReader) *GenerationOriginals {
	return &GenerationOriginals{projects, files}
}

var _ coregeneration.UploadOriginals = (*GenerationOriginals)(nil)

func generationOriginalChanged() error {
	return fault.New(409, "generation_original_changed", "生成原件与当前项目或冻结版本不匹配")
}
func (g *GenerationOriginals) scope(ctx context.Context, in coregeneration.UploadInput) (assets.ReferenceChange, error) {
	if g == nil || g.projects == nil || g.files == nil {
		return assets.ReferenceChange{}, fault.New(503, "generation_originals_unavailable", "当前原件读取组件尚未连接")
	}
	if err := coregeneration.ValidateUploadSet([]coregeneration.UploadInput{in}); err != nil {
		return assets.ReferenceChange{}, err
	}
	if _, err := g.projects.Get(ctx, in.Owner, in.Project); err != nil {
		return assets.ReferenceChange{}, err
	}
	ids, carried := []string{in.AssetID}, []string{}
	return assets.ReferenceChange{RequestID: in.Key(), Kind: "generation", ResourceID: in.Project, Expected: -1, Assets: ids, MetadataAssets: &ids, CarriedAssets: &carried}, nil
}
func (g *GenerationOriginals) validate(ctx context.Context, in coregeneration.UploadInput, description assets.Description) (coregeneration.UploadOriginal, error) {
	if description.ID != in.AssetID || description.Revision != in.Revision || description.OriginalFilename != in.Name || description.MIMEType != in.MIME || description.ByteSize != in.Bytes {
		return coregeneration.UploadOriginal{}, generationOriginalChanged()
	}
	if _, err := g.projects.Get(ctx, in.Owner, in.Project); err != nil {
		return coregeneration.UploadOriginal{}, err
	}
	if err := ctx.Err(); err != nil {
		return coregeneration.UploadOriginal{}, err
	}
	return coregeneration.UploadOriginal{Owner: in.Owner, Project: in.Project, AssetID: in.AssetID, Revision: in.Revision, Bytes: in.Bytes, Name: in.Name, MIME: in.MIME}, nil
}
func (g *GenerationOriginals) Check(ctx context.Context, in coregeneration.UploadInput) (coregeneration.UploadOriginal, error) {
	change, err := g.scope(ctx, in)
	if err != nil {
		return coregeneration.UploadOriginal{}, err
	}
	description, err := g.files.DescribeSelectedOriginal(ctx, in.Owner, "visual", change, in.AssetID)
	if err != nil {
		return coregeneration.UploadOriginal{}, err
	}
	return g.validate(ctx, in, description)
}
func (g *GenerationOriginals) Open(ctx context.Context, in coregeneration.UploadInput) (*os.File, coregeneration.UploadOriginal, error) {
	change, err := g.scope(ctx, in)
	if err != nil {
		return nil, coregeneration.UploadOriginal{}, err
	}
	file, description, err := g.files.ContentSelectedOriginal(ctx, in.Owner, "visual", change, in.AssetID)
	if err != nil {
		if file != nil {
			file.Close()
		}
		return nil, coregeneration.UploadOriginal{}, err
	}
	if file == nil {
		return nil, coregeneration.UploadOriginal{}, generationOriginalChanged()
	}
	original, err := g.validate(ctx, in, description)
	if err != nil {
		file.Close()
		return nil, coregeneration.UploadOriginal{}, err
	}
	return file, original, nil
}
