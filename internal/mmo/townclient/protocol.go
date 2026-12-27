package townclient

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	"time"
)

// ApplySnapshot accepts the one shared wire DTO. The detached model copies
// validated fields so transport-owned slices can never modify render history.
func (b *Buffer) ApplySnapshot(v protocol.TownSnapshot, received time.Time) (bool, error) {
	if v.Type != protocol.SnapshotMessageType || len(v.Peers) > protocol.MaxTownPeers {
		return false, ErrSnapshot
	}
	f := Frame{Channel: v.ChannelID, Sequence: v.Sequence, ServerTick: v.ServerTick, Peers: make([]Peer, 0, len(v.Peers))}
	for _, p := range v.Peers {
		f.Peers = append(f.Peers, Peer{ID: p.PublicActorID, Name: p.DisplayName, X: p.X, Y: p.Y, Facing: string(p.Facing), Motion: string(p.Motion), Appearance: p.AppearanceKey})
	}
	return b.Apply(f, received)
}
func (s *Selector) SetResponse(v protocol.ChannelsResponse) error {
	if len(v.Channels) > 256 {
		return ErrChannels
	}
	c := make([]Channel, 0, len(v.Channels))
	for _, p := range v.Channels {
		c = append(c, Channel{ID: p.ID, Online: p.Online, Capacity: p.Capacity})
	}
	return s.SetChannels(c)
}
