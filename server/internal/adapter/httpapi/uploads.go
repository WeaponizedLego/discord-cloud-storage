package httpapi

import (
	"context"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/files"
)

func toSession(s files.UploadSession) UploadSession {
	parent := string(s.ParentID)
	return UploadSession{
		Id: string(s.ID), GuildId: string(s.GuildID), ParentId: &parent, Name: s.Name, Size: s.Size,
		ChunkSize: s.ChunkSize, ChunkCount: s.ChunkCount, Received: s.Received, ExpiresAt: s.ExpiresAt,
	}
}

func (a *api) StartUpload(ctx context.Context, r StartUploadRequestObject) (StartUploadResponseObject, error) {
	if r.Body == nil {
		return nil, badRequest(errMissingBody)
	}
	s, err := a.s.files.StartUpload(ctx, uid(ctx), domain.GuildID(r.GuildId), nodeID(r.Body.ParentId), r.Body.Name, r.Body.Size)
	if err != nil {
		return nil, err
	}
	return StartUpload201JSONResponse(toSession(s)), nil
}

func (a *api) GetUpload(ctx context.Context, r GetUploadRequestObject) (GetUploadResponseObject, error) {
	s, err := a.s.files.GetUpload(ctx, uid(ctx), domain.NodeID(r.UploadId))
	if err != nil {
		return nil, err
	}
	return GetUpload200JSONResponse(toSession(s)), nil
}

func (a *api) UploadChunk(ctx context.Context, r UploadChunkRequestObject) (UploadChunkResponseObject, error) {
	rc, err := a.s.files.PutChunk(ctx, uid(ctx), domain.NodeID(r.UploadId), r.Index, r.Body)
	if err != nil {
		return nil, err
	}
	return UploadChunk200JSONResponse{Index: rc.Index, Size: rc.Size, ChannelName: rc.ChannelName}, nil
}

func (a *api) CompleteUpload(ctx context.Context, r CompleteUploadRequestObject) (CompleteUploadResponseObject, error) {
	e, err := a.s.files.CompleteUpload(ctx, uid(ctx), domain.NodeID(r.UploadId))
	if err != nil {
		return nil, err
	}
	return CompleteUpload201JSONResponse(toNode(e)), nil
}

func (a *api) AbortUpload(ctx context.Context, r AbortUploadRequestObject) (AbortUploadResponseObject, error) {
	if err := a.s.files.AbortUpload(ctx, uid(ctx), domain.NodeID(r.UploadId)); err != nil {
		return nil, err
	}
	return AbortUpload204Response{}, nil
}
