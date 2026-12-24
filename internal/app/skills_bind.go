package app

import (
	"context"
	"fmt"

	"github.com/what1f/kitter/internal/core"
	"github.com/what1f/kitter/internal/domain"
)

// BindGitRequest / BindGitResult re-export core bind types for the UI layer.
type (
	BindGitRequest = core.BindGitRequest
	BindGitResult  = core.GitBindResult
)

// BindGitOutcome pairs a bind result with its error for channel delivery.
type BindGitOutcome struct {
	Result BindGitResult
	Err    error
}

// BindGitScanSession wraps a live core Git bind scan so dialogs can inspect candidates
// and confirm a binding asynchronously with automatic Store refresh.
type BindGitScanSession struct {
	store *SkillsStore
	sess  *core.GitBindSession
}

// ScanBindGitRepo validates the target skill and scans the Git repository on the caller's goroutine.
func (s *SkillsStore) ScanBindGitRepo(ctx context.Context, selector string, req core.BindGitRequest) (*BindGitScanSession, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	sess, err := s.root.svc.ScanBindGitRepo(ctx, selector, req)
	if err != nil {
		return nil, err
	}
	return &BindGitScanSession{store: s, sess: sess}, nil
}

// ScanBindGitRepoAsync runs ScanBindGitRepo on the Store's tracked background worker
// and posts the result to the UI thread via onDone.
func (s *SkillsStore) ScanBindGitRepoAsync(
	ctx context.Context,
	selector string,
	req core.BindGitRequest,
	onDone func(*BindGitScanSession, error),
) {
	s.root.runAsync(func() error {
		sess, err := s.ScanBindGitRepo(ctx, selector, req)
		s.root.Post(func() {
			if onDone != nil {
				onDone(sess, err)
			}
		})
		return nil
	})
}

// Candidates returns a copy of the discovered repository skill candidates.
func (b *BindGitScanSession) Candidates() []domain.SourceCandidate {
	if b == nil || b.sess == nil {
		return nil
	}
	return b.sess.Candidates()
}

// AutoMatch returns the unique candidate that should be bound automatically.
func (b *BindGitScanSession) AutoMatch() (domain.SourceCandidate, bool) {
	if b == nil || b.sess == nil {
		return domain.SourceCandidate{}, false
	}
	return b.sess.AutoMatch()
}

// Bind confirms the selected candidate on the tracked background worker, refreshes the
// SkillsStore on success, and delivers the outcome on the returned channel.
func (b *BindGitScanSession) Bind(ctx context.Context, candidate domain.SourceCandidate) <-chan BindGitOutcome {
	out := make(chan BindGitOutcome, 1)
	if b == nil || b.sess == nil {
		out <- BindGitOutcome{Err: fmt.Errorf("bind session is empty: %w", domain.ErrInvalidArgument)}
		close(out)
		return out
	}
	b.store.root.runAsync(func() error {
		res, err := b.sess.Bind(ctx, candidate)
		if err == nil {
			_ = b.sess.Close()
			b.store.root.syncFromCore()
			if rerr := b.store.Refresh(); rerr != nil {
				err = rerr
			}
			_ = b.store.root.Projects.Refresh()
		}
		out <- BindGitOutcome{Result: res, Err: err}
		close(out)
		return err
	})
	return out
}

// Close removes the temporary staging directory owned by this bind session.
func (b *BindGitScanSession) Close() error {
	if b == nil || b.sess == nil {
		return nil
	}
	return b.sess.Close()
}
