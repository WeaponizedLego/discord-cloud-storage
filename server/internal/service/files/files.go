// Package files is Shardbox's core: the per-user folder tree, streaming
// uploads into encrypted chunks, ranged downloads, trash, shares and health
// checks. It knows nothing about Discord: chunks go to a BlobStore.
package files

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/chunk"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// RootName is the name of every user's root folder.
const RootName = "Vault"

// Config tunes the service.
type Config struct {
	// ChunkSize is the plaintext size of each chunk.
	ChunkSize int
	// Concurrency is how many chunks upload at once per file.
	Concurrency int
	// PublicURL is the web UI's base URL, for share links.
	PublicURL string
	Now       func() time.Time
	NewID     func() string
	NewToken  func() string
	Log       *slog.Logger
}

// Service implements the file operations.
type Service struct {
	store  Store
	blobs  BlobStore
	access Access
	keys   Keys
	cfg    Config
}

// New returns a Service.
func New(store Store, blobs BlobStore, access Access, keys Keys, cfg Config) *Service {
	if cfg.ChunkSize <= 0 {
		cfg.ChunkSize = chunk.DefaultSize
	}
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 3
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	cfg.PublicURL = strings.TrimRight(cfg.PublicURL, "/")
	return &Service{store: store, blobs: blobs, access: access, keys: keys, cfg: cfg}
}

// Entry is a node as the API shows it.
type Entry struct {
	domain.Node
	// Path is the parent folder path ("Vault / Projects"), set in listings
	// that span folders.
	Path    string
	Shared  bool
	Missing []int
}

// Listing is a folder and its children.
type Listing struct {
	Folder   Entry
	Crumbs   []domain.Crumb
	Children []Entry
}

// ChunkInfo says where one chunk lives.
type ChunkInfo struct {
	domain.Chunk
	ChannelName string
}

// VerifyResult is the outcome of a health check.
type VerifyResult struct {
	Total   int
	Missing []int
}

// --- lookups and permission checks ---

// root returns (creating on first use) the user's root folder in a guild.
func (s *Service) root(ctx context.Context, user domain.UserID, guild domain.GuildID) (domain.Node, error) {
	n, err := s.store.RootFolder(ctx, guild, user)
	if !errors.Is(err, domain.ErrNotFound) {
		return n, err
	}
	now := s.cfg.Now()
	n = domain.Node{ID: domain.NodeID(s.cfg.NewID()), GuildID: guild, OwnerID: user, Name: RootName, Kind: domain.KindFolder, CreatedAt: now, UpdatedAt: now}
	if err := s.store.CreateNode(ctx, n); err != nil {
		if errors.Is(err, domain.ErrConflict) { // created concurrently
			return s.store.RootFolder(ctx, guild, user)
		}
		return n, err
	}
	return n, nil
}

// owned loads a node the user owns in a guild they may still use. Nodes of
// other users look like they do not exist.
func (s *Service) owned(ctx context.Context, user domain.UserID, id domain.NodeID) (domain.Node, error) {
	n, err := s.store.GetNode(ctx, id)
	if err != nil {
		return n, err
	}
	if n.OwnerID != user {
		return domain.Node{}, fmt.Errorf("node %s: %w", id, domain.ErrNotFound)
	}
	if _, _, err := s.access.Authorize(ctx, user, n.GuildID); err != nil {
		return domain.Node{}, err
	}
	return n, nil
}

func (s *Service) liveFolder(ctx context.Context, user domain.UserID, guild domain.GuildID, id *domain.NodeID) (domain.Node, error) {
	if id == nil || *id == "" {
		return s.root(ctx, user, guild)
	}
	n, err := s.owned(ctx, user, *id)
	if err != nil {
		return n, err
	}
	if n.GuildID != guild || n.Kind != domain.KindFolder || n.TrashedAt != nil {
		return domain.Node{}, fmt.Errorf("folder %s: %w", *id, domain.ErrNotFound)
	}
	return n, nil
}

// --- entries ---

func (s *Service) entries(ctx context.Context, nodes []domain.Node, withPath bool) ([]Entry, error) {
	ids := make([]domain.NodeID, len(nodes))
	for i, n := range nodes {
		ids[i] = n.ID
	}
	shared, err := s.store.ActiveShares(ctx, ids, s.cfg.Now())
	if err != nil {
		return nil, err
	}
	out := make([]Entry, len(nodes))
	for i, n := range nodes {
		e := Entry{Node: n, Shared: shared[n.ID]}
		if n.Kind == domain.KindFolder {
			if e.Size, e.ChunkCount, err = s.store.FolderTotals(ctx, n.ID); err != nil {
				return nil, err
			}
		}
		if withPath && n.ParentID != nil {
			crumbs, err := s.store.Ancestors(ctx, *n.ParentID)
			if err != nil {
				return nil, err
			}
			names := make([]string, len(crumbs))
			for j, c := range crumbs {
				names[j] = c.Name
			}
			e.Path = strings.Join(names, " / ")
		}
		out[i] = e
	}
	return out, nil
}

func (s *Service) entry(ctx context.Context, n domain.Node) (Entry, error) {
	es, err := s.entries(ctx, []domain.Node{n}, true)
	if err != nil {
		return Entry{}, err
	}
	e := es[0]
	if n.Damaged {
		cs, err := s.store.Chunks(ctx, n.ID)
		if err != nil {
			return Entry{}, err
		}
		for _, c := range cs {
			if c.Missing {
				e.Missing = append(e.Missing, c.Index)
			}
		}
	}
	return e, nil
}

// --- reading the tree ---

// List returns a folder (the root when folder is nil) and its live children.
func (s *Service) List(ctx context.Context, user domain.UserID, guild domain.GuildID, folder *domain.NodeID) (Listing, error) {
	if _, _, err := s.access.Authorize(ctx, user, guild); err != nil {
		return Listing{}, err
	}
	f, err := s.liveFolder(ctx, user, guild, folder)
	if err != nil {
		return Listing{}, err
	}
	kids, err := s.store.Children(ctx, f.ID)
	if err != nil {
		return Listing{}, err
	}
	crumbs, err := s.store.Ancestors(ctx, f.ID)
	if err != nil {
		return Listing{}, err
	}
	fe, err := s.entry(ctx, f)
	if err != nil {
		return Listing{}, err
	}
	children, err := s.entries(ctx, kids, false)
	return Listing{Folder: fe, Crumbs: crumbs, Children: children}, err
}

// Get returns one node.
func (s *Service) Get(ctx context.Context, user domain.UserID, id domain.NodeID) (Entry, error) {
	n, err := s.owned(ctx, user, id)
	if err != nil {
		return Entry{}, err
	}
	return s.entry(ctx, n)
}

type listFn func(ctx context.Context, guild domain.GuildID, owner domain.UserID) ([]domain.Node, error)

func (s *Service) listAcross(ctx context.Context, user domain.UserID, guild domain.GuildID, fn listFn) ([]Entry, error) {
	if _, _, err := s.access.Authorize(ctx, user, guild); err != nil {
		return nil, err
	}
	nodes, err := fn(ctx, guild, user)
	if err != nil {
		return nil, err
	}
	return s.entries(ctx, nodes, true)
}

// Search finds nodes by name in every folder.
func (s *Service) Search(ctx context.Context, user domain.UserID, guild domain.GuildID, query string) ([]Entry, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, fmt.Errorf("empty search: %w", domain.ErrInvalid)
	}
	return s.listAcross(ctx, user, guild, func(ctx context.Context, g domain.GuildID, o domain.UserID) ([]domain.Node, error) {
		return s.store.Search(ctx, g, o, query, 100)
	})
}

// Recent lists recently changed files.
func (s *Service) Recent(ctx context.Context, user domain.UserID, guild domain.GuildID) ([]Entry, error) {
	return s.listAcross(ctx, user, guild, func(ctx context.Context, g domain.GuildID, o domain.UserID) ([]domain.Node, error) {
		return s.store.Recent(ctx, g, o, 30)
	})
}

// Shared lists files with an active share link.
func (s *Service) Shared(ctx context.Context, user domain.UserID, guild domain.GuildID) ([]Entry, error) {
	return s.listAcross(ctx, user, guild, func(ctx context.Context, g domain.GuildID, o domain.UserID) ([]domain.Node, error) {
		return s.store.SharedNodes(ctx, g, o, s.cfg.Now())
	})
}

// Trash lists trashed nodes.
func (s *Service) Trash(ctx context.Context, user domain.UserID, guild domain.GuildID) ([]Entry, error) {
	return s.listAcross(ctx, user, guild, s.store.Trashed)
}

// --- changing the tree ---

// CreateFolder makes a folder (in the root when parent is nil).
func (s *Service) CreateFolder(ctx context.Context, user domain.UserID, guild domain.GuildID, parent *domain.NodeID, name string) (Entry, error) {
	if err := domain.ValidateName(name); err != nil {
		return Entry{}, err
	}
	if _, _, err := s.access.Authorize(ctx, user, guild); err != nil {
		return Entry{}, err
	}
	p, err := s.liveFolder(ctx, user, guild, parent)
	if err != nil {
		return Entry{}, err
	}
	now := s.cfg.Now()
	n := domain.Node{ID: domain.NodeID(s.cfg.NewID()), GuildID: guild, OwnerID: user, ParentID: &p.ID, Name: name, Kind: domain.KindFolder, CreatedAt: now, UpdatedAt: now}
	if err := s.store.CreateNode(ctx, n); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			return Entry{}, fmt.Errorf("%q already exists here: %w", name, domain.ErrConflict)
		}
		return Entry{}, err
	}
	return s.entry(ctx, n)
}

// Update renames and/or moves a node. Only metadata changes.
func (s *Service) Update(ctx context.Context, user domain.UserID, id domain.NodeID, name *string, parent *domain.NodeID) (Entry, error) {
	n, err := s.owned(ctx, user, id)
	if err != nil {
		return Entry{}, err
	}
	if n.IsRoot() {
		return Entry{}, fmt.Errorf("the root folder cannot be renamed or moved: %w", domain.ErrInvalid)
	}
	if n.TrashedAt != nil {
		return Entry{}, fmt.Errorf("restore %q before changing it: %w", n.Name, domain.ErrConflict)
	}
	if name != nil {
		if err := domain.ValidateName(*name); err != nil {
			return Entry{}, err
		}
		n.Name = *name
	}
	if parent != nil && *parent != *n.ParentID {
		target, err := s.liveFolder(ctx, user, n.GuildID, parent)
		if err != nil {
			return Entry{}, err
		}
		crumbs, err := s.store.Ancestors(ctx, target.ID)
		if err != nil {
			return Entry{}, err
		}
		if slices.ContainsFunc(crumbs, func(c domain.Crumb) bool { return c.ID == n.ID }) {
			return Entry{}, fmt.Errorf("cannot move a folder into itself: %w", domain.ErrInvalid)
		}
		n.ParentID = &target.ID
	}
	n.UpdatedAt = s.cfg.Now()
	if err := s.store.UpdateNode(ctx, n); err != nil {
		if errors.Is(err, domain.ErrConflict) {
			return Entry{}, fmt.Errorf("%q already exists there: %w", n.Name, domain.ErrConflict)
		}
		return Entry{}, err
	}
	return s.entry(ctx, n)
}

// Delete moves a node and everything under it to the trash.
func (s *Service) Delete(ctx context.Context, user domain.UserID, id domain.NodeID) error {
	n, err := s.owned(ctx, user, id)
	if err != nil {
		return err
	}
	if n.IsRoot() {
		return fmt.Errorf("the root folder cannot be trashed: %w", domain.ErrInvalid)
	}
	if n.TrashedAt != nil {
		return nil
	}
	return s.store.TrashSubtree(ctx, id, s.cfg.Now())
}

// Restore brings a trashed node back. If its folder is gone or trashed it
// lands in the root; if its name is taken it gets a " (n)" suffix.
func (s *Service) Restore(ctx context.Context, user domain.UserID, id domain.NodeID) (Entry, error) {
	n, err := s.owned(ctx, user, id)
	if err != nil {
		return Entry{}, err
	}
	if n.TrashedAt == nil {
		return s.entry(ctx, n)
	}
	parent, err := s.store.GetNode(ctx, *n.ParentID)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && parent.TrashedAt != nil) {
		root, rerr := s.root(ctx, user, n.GuildID)
		if rerr != nil {
			return Entry{}, rerr
		}
		n.ParentID = &root.ID
	} else if err != nil {
		return Entry{}, err
	}
	names, err := s.store.ChildNames(ctx, *n.ParentID)
	if err != nil {
		return Entry{}, err
	}
	n.Name = uniqueName(n.Name, names)
	n.UpdatedAt = s.cfg.Now()
	if err := s.store.UpdateNode(ctx, n); err != nil {
		return Entry{}, err
	}
	if err := s.store.RestoreSubtree(ctx, n.ID); err != nil {
		return Entry{}, err
	}
	n.TrashedAt = nil
	return s.entry(ctx, n)
}

// uniqueName returns name, or "base (n).ext" if name is taken.
func uniqueName(name string, taken map[string]bool) string {
	if !taken[name] {
		return name
	}
	ext := path.Ext(name)
	base := strings.TrimSuffix(name, ext)
	if base == "" { // dotfiles like ".env"
		base, ext = name, ""
	}
	for i := 1; ; i++ {
		candidate := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if !taken[candidate] && len(candidate) <= domain.MaxNameLen {
			return candidate
		}
	}
}

// --- chunk health ---

// Chunks says where each chunk of a file lives.
func (s *Service) Chunks(ctx context.Context, user domain.UserID, id domain.NodeID) ([]ChunkInfo, error) {
	n, err := s.owned(ctx, user, id)
	if err != nil {
		return nil, err
	}
	_, chans, err := s.access.Authorize(ctx, user, n.GuildID)
	if err != nil {
		return nil, err
	}
	names := map[domain.ChannelID]string{}
	for _, c := range chans {
		names[c.ID] = c.Name
	}
	cs, err := s.store.Chunks(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]ChunkInfo, len(cs))
	for i, c := range cs {
		out[i] = ChunkInfo{Chunk: c, ChannelName: names[c.Ref.ChannelID]}
	}
	return out, nil
}

// Verify checks that every chunk message still exists and records the result.
func (s *Service) Verify(ctx context.Context, user domain.UserID, id domain.NodeID) (VerifyResult, error) {
	n, err := s.owned(ctx, user, id)
	if err != nil {
		return VerifyResult{}, err
	}
	if n.Kind != domain.KindFile {
		return VerifyResult{}, fmt.Errorf("only files have chunks: %w", domain.ErrInvalid)
	}
	cs, err := s.store.Chunks(ctx, id)
	if err != nil {
		return VerifyResult{}, err
	}
	missing := []int{}
	for _, c := range cs {
		ok, err := s.blobs.Exists(ctx, c.Ref)
		if err != nil {
			return VerifyResult{}, fmt.Errorf("check chunk %d: %w", c.Index, err)
		}
		if !ok {
			missing = append(missing, c.Index)
		}
	}
	if err := s.store.SetMissing(ctx, id, missing); err != nil {
		return VerifyResult{}, err
	}
	return VerifyResult{Total: len(cs), Missing: missing}, nil
}
