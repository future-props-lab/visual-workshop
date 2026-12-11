package generationresult

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"io"
	"os"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediarender"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/privatefile"
	"github.com/future-props-lab/visual-workshop/internal/coregeneration"
)

type Materializer struct {
	Repository  Repository
	Originals   Originals
	Core        Core
	StagingRoot string
}

func (m Materializer) verifyPublished(ctx context.Context, r Request, record Record, fresh func(context.Context) error) (Published, error) {
	if record.State != "published" || record.Asset == nil {
		return Published{}, Pending()
	}
	file, current, err := m.Originals.Open(ctx, r.Owner, record.Asset.ID)
	if err != nil {
		return Published{}, err
	}
	defer file.Close()
	if current != *record.Asset {
		return Published{}, conflict()
	}
	version, err := file.Stat()
	if err != nil {
		return Published{}, err
	}
	digest, err := coregeneration.FingerprintOriginal(ctx, file, r.Resource.ByteSize)
	if err != nil {
		return Published{}, err
	}
	if digest != r.Resource.SHA256 {
		return Published{}, conflict()
	}
	if err = fresh(ctx); err != nil {
		return Published{}, err
	}
	again, metadata, err := m.Originals.Open(ctx, r.Owner, current.ID)
	if err != nil {
		return Published{}, err
	}
	defer again.Close()
	newVersion, err := again.Stat()
	if err != nil {
		return Published{}, err
	}
	if metadata != current || !mediarender.SameOriginalVersion(version, newVersion) {
		return Published{}, conflict()
	}
	if err = fresh(ctx); err != nil {
		return Published{}, err
	}
	return Published{Asset: current, ReceiptID: r.ReceiptID()}, nil
}

// Materialize has exactly one new-Claim physical writer. An old writing/staged
// intent is observable but cannot mint a second upload or model execution.
// Both DBs remain separate: the caller records this exact receipt in its own
// Canvas/task transaction, then delivers references before marking completed.
func (m Materializer) Materialize(ctx context.Context, token string, request Request, fresh func(context.Context) error) (published Published, problem error) {
	if ctx == nil || m.Repository == nil || m.Originals == nil || m.Core == nil || fresh == nil || token == "" {
		return Published{}, Pending()
	}
	raw, err := request.PrivateJSON()
	if err != nil {
		return Published{}, err
	}
	r, err := ParseRequest(raw)
	if err != nil {
		return Published{}, err
	}
	if err = fresh(ctx); err != nil {
		return Published{}, err
	}
	if _, err = privatefile.CheckRoot(m.StagingRoot); err != nil {
		return Published{}, err
	}
	record, created, err := m.Repository.Claim(ctx, r)
	if err != nil {
		return Published{}, err
	}
	if !created {
		return m.verifyPublished(ctx, r, record, fresh)
	}
	// The disposable copy is rooted through held NOFOLLOW directory handles;
	// cleanup cannot follow an ancestor swapped while Core streams a chunk.
	parent, err := privatefile.OpenDirectory(m.StagingRoot, "visual-generation-results", true)
	if err != nil {
		return Published{}, err
	}
	defer parent.Close()
	name := uuid.NewString()
	child, err := parent.Child(name, true)
	if err != nil {
		return Published{}, err
	}
	defer child.Close()
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		problem = errors.Join(problem, parent.RemoveDirectory(cleanup, name))
	}()
	if err = fresh(ctx); err != nil {
		return Published{}, err
	}
	copyCtx, cancelCopy := context.WithCancel(ctx)
	defer cancelCopy()
	reader, writer := io.Pipe()
	copied := make(chan error, 1)
	go func() {
		err := m.Core.CopyResource(copyCtx, token, r.Resource, MaxBytes, writer)
		writer.CloseWithError(err)
		copied <- err
	}()
	n, writeErr := child.Replace(copyCtx, "original", reader, r.Resource.ByteSize, func(prior *os.File) error {
		if prior != nil {
			return conflict()
		}
		return nil
	})
	reader.CloseWithError(writeErr)
	if writeErr != nil {
		cancelCopy()
	}
	copyErr := <-copied
	if writeErr != nil || copyErr != nil {
		return Published{}, errors.Join(writeErr, copyErr)
	}
	if n != r.Resource.ByteSize {
		return Published{}, conflict()
	}
	file, err := child.Open("original", r.Resource.ByteSize)
	if err != nil {
		return Published{}, err
	}
	defer file.Close()
	digest, err := coregeneration.FingerprintOriginal(ctx, file, r.Resource.ByteSize)
	if err != nil {
		return Published{}, err
	}
	if digest != r.Resource.SHA256 {
		return Published{}, conflict()
	}
	if err = fresh(ctx); err != nil {
		return Published{}, err
	}
	lease, err := m.Originals.Prepare(ctx, r, file)
	if err != nil {
		if lease != nil {
			err = errors.Join(err, lease.Close())
		}
		return Published{}, err
	}
	if lease == nil {
		return Published{}, Pending()
	}
	defer func() { problem = errors.Join(problem, lease.Close()) }()
	discard := func(cause error) (Published, error) {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return Published{}, errors.Join(cause, lease.DiscardKnownRollback(cleanup))
	}
	asset := lease.Record()
	asset.DisplayName = DefaultDisplayName(r.Filename)
	if err = ValidateAsset(r, asset); err != nil {
		return discard(err)
	}
	if err = fresh(ctx); err != nil {
		return discard(err)
	}
	if err = m.Repository.Staged(ctx, r, asset); err != nil {
		return Published{}, err
	} // acknowledgement may be unknown: retain lease
	if err = fresh(ctx); err != nil {
		return discard(err)
	}
	result, err := m.Repository.Publish(ctx, r, asset)
	if err != nil {
		var rollback *KnownRollback
		if errors.As(err, &rollback) {
			return discard(err)
		}
		return Published{}, err
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err = lease.Committed(finish); err != nil {
		return result, err
	}
	if err = fresh(ctx); err != nil {
		return result, err
	} // confirmed local receipt is retained, never returned to an old HTTP actor
	return result, nil
}

// Preserve a concrete assets type in public port documentation without passing
// a data path or borrowing another provider's publication implementation.
var _ Originals = AssetOriginals{Store: (*assets.Store)(nil)}
