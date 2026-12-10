package files

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// MaxShareHours caps how long a link lives (30 days).
const MaxShareHours = 720

// ShareLink is a share plus its public URL.
type ShareLink struct {
	domain.Share
	URL string
}

func (s *Service) link(sh domain.Share) ShareLink {
	return ShareLink{Share: sh, URL: s.cfg.PublicURL + "/s/" + sh.Token}
}

// CreateShare makes (or replaces) a public link to a file.
func (s *Service) CreateShare(ctx context.Context, user domain.UserID, id domain.NodeID, hours int) (ShareLink, error) {
	if hours == 0 {
		hours = 7 * 24
	}
	if hours < 1 || hours > MaxShareHours {
		return ShareLink{}, fmt.Errorf("links last 1 to %d hours: %w", MaxShareHours, domain.ErrInvalid)
	}
	n, err := s.OpenFile(ctx, user, id)
	if err != nil {
		return ShareLink{}, err
	}
	now := s.cfg.Now()
	sh := domain.Share{Token: s.cfg.NewToken(), NodeID: n.ID, ExpiresAt: now.Add(time.Duration(hours) * time.Hour), CreatedAt: now}
	if err := s.store.PutShare(ctx, sh); err != nil {
		return ShareLink{}, err
	}
	return s.link(sh), nil
}

// GetShare returns a file's active link.
func (s *Service) GetShare(ctx context.Context, user domain.UserID, id domain.NodeID) (ShareLink, error) {
	if _, err := s.owned(ctx, user, id); err != nil {
		return ShareLink{}, err
	}
	sh, err := s.store.ShareByNode(ctx, id)
	if err != nil {
		return ShareLink{}, err
	}
	if !s.cfg.Now().Before(sh.ExpiresAt) {
		return ShareLink{}, fmt.Errorf("share expired: %w", domain.ErrNotFound)
	}
	return s.link(sh), nil
}

// DeleteShare revokes a file's link.
func (s *Service) DeleteShare(ctx context.Context, user domain.UserID, id domain.NodeID) error {
	if _, err := s.owned(ctx, user, id); err != nil {
		return err
	}
	return s.store.DeleteShare(ctx, id)
}

// ResolveShare finds the file behind a public token. No session needed:
// the token is the credential. Expired, trashed or unknown all look alike.
func (s *Service) ResolveShare(ctx context.Context, token string) (domain.Node, domain.Share, error) {
	gone := fmt.Errorf("share link: %w", domain.ErrNotFound)
	sh, err := s.store.ShareByToken(ctx, token)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.Node{}, domain.Share{}, gone
	}
	if err != nil {
		return domain.Node{}, domain.Share{}, err
	}
	n, err := s.store.GetNode(ctx, sh.NodeID)
	if err != nil || n.TrashedAt != nil || n.Kind != domain.KindFile || !s.cfg.Now().Before(sh.ExpiresAt) {
		return domain.Node{}, domain.Share{}, gone
	}
	return n, sh, nil
}
