package httpapi

import (
	"context"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/files"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/guilds"
)

// api implements the generated StrictServerInterface. Handlers return either
// a success response or an error; errors are rendered by Server.writeError.
type api struct{ s *Server }

var _ StrictServerInterface = (*api)(nil)

func uid(ctx context.Context) domain.UserID { return userFrom(ctx).ID }

func nodeID(id *string) *domain.NodeID {
	if id == nil || *id == "" {
		return nil
	}
	n := domain.NodeID(*id)
	return &n
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// --- conversions from domain to wire types ---

func toNode(e files.Entry) Node {
	n := Node{
		Id: string(e.ID), GuildId: string(e.GuildID), Name: e.Name, Kind: NodeKind(e.Kind),
		Size: e.Size, ChunkCount: e.ChunkCount, Mime: strPtr(e.Mime), Status: NodeStatusReady,
		Shared: e.Shared, Path: strPtr(e.Path), CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt, TrashedAt: e.TrashedAt,
	}
	if e.ParentID != nil {
		p := string(*e.ParentID)
		n.ParentId = &p
	}
	if e.Damaged {
		n.Status = NodeStatusDamaged
	}
	if len(e.Missing) > 0 {
		m := e.Missing
		n.MissingChunks = &m
	}
	return n
}

func toNodes(es []files.Entry) []Node {
	out := make([]Node, len(es))
	for i, e := range es {
		out[i] = toNode(e)
	}
	return out
}

func toGuild(o guilds.Overview) Guild {
	chs := make([]Channel, len(o.Channels))
	for i, c := range o.Channels {
		chs[i] = Channel{Id: string(c.ID), Name: c.Name, Role: ChannelRole(c.Role)}
	}
	return Guild{
		Id: string(o.Guild.ID), Name: o.Guild.Name, IconUrl: strPtr(o.Guild.IconURL), Status: GuildStatus(o.Guild.Status),
		Channels: chs, Stats: Stats{Files: o.Stats.Files, Bytes: o.Stats.Bytes, Chunks: o.Stats.Chunks},
	}
}

func toShare(l files.ShareLink) ShareLink {
	return ShareLink{Token: l.Token, Url: l.URL, ExpiresAt: l.ExpiresAt}
}

// --- account and guilds ---

func (a *api) GetMe(ctx context.Context, _ GetMeRequestObject) (GetMeResponseObject, error) {
	u := userFrom(ctx)
	return GetMe200JSONResponse{Id: string(u.ID), Username: u.Username, DisplayName: strPtr(u.DisplayName), AvatarUrl: strPtr(u.AvatarURL)}, nil
}

func (a *api) ListGuilds(ctx context.Context, _ ListGuildsRequestObject) (ListGuildsResponseObject, error) {
	gs, err := a.s.guilds.List(ctx, uid(ctx))
	if err != nil {
		return nil, err
	}
	out := make(ListGuilds200JSONResponse, len(gs))
	for i, g := range gs {
		out[i] = GuildSummary{Id: string(g.GuildID), Name: g.Name, IconUrl: strPtr(g.IconURL), CanManage: g.CanManage, Connected: g.Connected}
		if g.ApproximateMemberCount > 0 {
			c := g.ApproximateMemberCount
			out[i].ApproximateMemberCount = &c
		}
	}
	return out, nil
}

func (a *api) GetGuild(ctx context.Context, r GetGuildRequestObject) (GetGuildResponseObject, error) {
	o, err := a.s.guilds.Get(ctx, uid(ctx), domain.GuildID(r.GuildId))
	if err != nil {
		return nil, err
	}
	return GetGuild200JSONResponse(toGuild(o)), nil
}

func (a *api) CreateInvite(ctx context.Context, r CreateInviteRequestObject) (CreateInviteResponseObject, error) {
	g := domain.GuildID(r.GuildId)
	u, err := a.s.guilds.InviteURL(ctx, uid(ctx), g, a.s.inviteState(sessionFrom(ctx), g))
	if err != nil {
		return nil, err
	}
	return CreateInvite200JSONResponse{Url: u}, nil
}

func (a *api) ProvisionGuild(ctx context.Context, r ProvisionGuildRequestObject) (ProvisionGuildResponseObject, error) {
	o, err := a.s.guilds.Provision(ctx, uid(ctx), domain.GuildID(r.GuildId))
	if err != nil {
		return nil, err
	}
	return ProvisionGuild200JSONResponse(toGuild(o)), nil
}

// --- the tree ---

func (a *api) ListNodes(ctx context.Context, r ListNodesRequestObject) (ListNodesResponseObject, error) {
	l, err := a.s.files.List(ctx, uid(ctx), domain.GuildID(r.GuildId), nodeID(r.Params.ParentId))
	if err != nil {
		return nil, err
	}
	crumbs := make([]Crumb, len(l.Crumbs))
	for i, c := range l.Crumbs {
		crumbs[i] = Crumb{Id: string(c.ID), Name: c.Name}
	}
	return ListNodes200JSONResponse{Folder: toNode(l.Folder), Breadcrumbs: crumbs, Children: toNodes(l.Children)}, nil
}

func (a *api) CreateFolder(ctx context.Context, r CreateFolderRequestObject) (CreateFolderResponseObject, error) {
	if r.Body == nil {
		return nil, badRequest(errMissingBody)
	}
	e, err := a.s.files.CreateFolder(ctx, uid(ctx), domain.GuildID(r.GuildId), nodeID(r.Body.ParentId), r.Body.Name)
	if err != nil {
		return nil, err
	}
	return CreateFolder201JSONResponse(toNode(e)), nil
}

func (a *api) UploadFile(ctx context.Context, r UploadFileRequestObject) (UploadFileResponseObject, error) {
	e, err := a.s.files.Upload(ctx, uid(ctx), domain.GuildID(r.GuildId), nodeID(r.Params.ParentId), r.Params.Name, r.Body)
	if err != nil {
		return nil, err
	}
	return UploadFile201JSONResponse(toNode(e)), nil
}

func (a *api) SearchNodes(ctx context.Context, r SearchNodesRequestObject) (SearchNodesResponseObject, error) {
	es, err := a.s.files.Search(ctx, uid(ctx), domain.GuildID(r.GuildId), r.Params.Q)
	if err != nil {
		return nil, err
	}
	return SearchNodes200JSONResponse(toNodes(es)), nil
}

func (a *api) ListRecent(ctx context.Context, r ListRecentRequestObject) (ListRecentResponseObject, error) {
	es, err := a.s.files.Recent(ctx, uid(ctx), domain.GuildID(r.GuildId))
	if err != nil {
		return nil, err
	}
	return ListRecent200JSONResponse(toNodes(es)), nil
}

func (a *api) ListShared(ctx context.Context, r ListSharedRequestObject) (ListSharedResponseObject, error) {
	es, err := a.s.files.Shared(ctx, uid(ctx), domain.GuildID(r.GuildId))
	if err != nil {
		return nil, err
	}
	return ListShared200JSONResponse(toNodes(es)), nil
}

func (a *api) ListTrash(ctx context.Context, r ListTrashRequestObject) (ListTrashResponseObject, error) {
	es, err := a.s.files.Trash(ctx, uid(ctx), domain.GuildID(r.GuildId))
	if err != nil {
		return nil, err
	}
	return ListTrash200JSONResponse(toNodes(es)), nil
}

func (a *api) GetNode(ctx context.Context, r GetNodeRequestObject) (GetNodeResponseObject, error) {
	e, err := a.s.files.Get(ctx, uid(ctx), domain.NodeID(r.NodeId))
	if err != nil {
		return nil, err
	}
	return GetNode200JSONResponse(toNode(e)), nil
}

func (a *api) UpdateNode(ctx context.Context, r UpdateNodeRequestObject) (UpdateNodeResponseObject, error) {
	if r.Body == nil {
		return nil, badRequest(errMissingBody)
	}
	e, err := a.s.files.Update(ctx, uid(ctx), domain.NodeID(r.NodeId), r.Body.Name, nodeID(r.Body.ParentId))
	if err != nil {
		return nil, err
	}
	return UpdateNode200JSONResponse(toNode(e)), nil
}

func (a *api) TrashNode(ctx context.Context, r TrashNodeRequestObject) (TrashNodeResponseObject, error) {
	if err := a.s.files.Delete(ctx, uid(ctx), domain.NodeID(r.NodeId)); err != nil {
		return nil, err
	}
	return TrashNode204Response{}, nil
}

func (a *api) RestoreNode(ctx context.Context, r RestoreNodeRequestObject) (RestoreNodeResponseObject, error) {
	e, err := a.s.files.Restore(ctx, uid(ctx), domain.NodeID(r.NodeId))
	if err != nil {
		return nil, err
	}
	return RestoreNode200JSONResponse(toNode(e)), nil
}

// --- chunks ---

func (a *api) ListChunks(ctx context.Context, r ListChunksRequestObject) (ListChunksResponseObject, error) {
	cs, err := a.s.files.Chunks(ctx, uid(ctx), domain.NodeID(r.NodeId))
	if err != nil {
		return nil, err
	}
	out := make(ListChunks200JSONResponse, len(cs))
	for i, c := range cs {
		out[i] = ChunkInfo{Index: c.Index, Size: c.Size, ChannelId: string(c.Ref.ChannelID), ChannelName: c.ChannelName, MessageId: string(c.Ref.MessageID), Present: !c.Missing}
	}
	return out, nil
}

func (a *api) VerifyNode(ctx context.Context, r VerifyNodeRequestObject) (VerifyNodeResponseObject, error) {
	res, err := a.s.files.Verify(ctx, uid(ctx), domain.NodeID(r.NodeId))
	if err != nil {
		return nil, err
	}
	return VerifyNode200JSONResponse{Total: res.Total, Present: res.Total - len(res.Missing), Missing: res.Missing}, nil
}

// --- sharing ---

func (a *api) CreateShare(ctx context.Context, r CreateShareRequestObject) (CreateShareResponseObject, error) {
	hours := 0
	if r.Body != nil && r.Body.ExpiresInHours != nil {
		hours = *r.Body.ExpiresInHours
	}
	l, err := a.s.files.CreateShare(ctx, uid(ctx), domain.NodeID(r.NodeId), hours)
	if err != nil {
		return nil, err
	}
	return CreateShare200JSONResponse(toShare(l)), nil
}

func (a *api) GetShareLink(ctx context.Context, r GetShareLinkRequestObject) (GetShareLinkResponseObject, error) {
	l, err := a.s.files.GetShare(ctx, uid(ctx), domain.NodeID(r.NodeId))
	if err != nil {
		return nil, err
	}
	return GetShareLink200JSONResponse(toShare(l)), nil
}

func (a *api) DeleteShare(ctx context.Context, r DeleteShareRequestObject) (DeleteShareResponseObject, error) {
	if err := a.s.files.DeleteShare(ctx, uid(ctx), domain.NodeID(r.NodeId)); err != nil {
		return nil, err
	}
	return DeleteShare204Response{}, nil
}

func (a *api) GetSharedFile(ctx context.Context, r GetSharedFileRequestObject) (GetSharedFileResponseObject, error) {
	n, sh, err := a.s.files.ResolveShare(ctx, r.Token)
	if err != nil {
		return nil, err
	}
	mimeType := n.Mime
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return GetSharedFile200JSONResponse{Name: n.Name, Size: n.Size, Mime: mimeType, ExpiresAt: sh.ExpiresAt}, nil
}
