package music

import "context"

// Editor works only with native IDs. A successful write means the service
// confirmed the desired state. Neither edits nor status reads switch sources.
type Editor interface {
	SongLiked(context.Context, string) (bool, error)
	SetSongLiked(context.Context, string, bool) error
	SongInPlaylist(context.Context, string, string) (bool, error)
	AddToPlaylist(context.Context, string, string) error
}

func (a Household) SongLiked(ctx context.Context, id string) (bool, error) {
	return a.Cloud.SongLiked(ctx, id)
}
func (a Household) SetSongLiked(ctx context.Context, id string, like bool) error {
	return a.Cloud.SetSongLiked(ctx, id, like)
}
func (a Household) SongInPlaylist(ctx context.Context, id, list string) (bool, error) {
	return a.Cloud.SongInPlaylist(ctx, id, list)
}
func (a Household) AddToPlaylist(ctx context.Context, id, list string) error {
	return a.Cloud.AddToPlaylist(ctx, id, list)
}
