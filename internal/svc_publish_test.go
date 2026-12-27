package internal_test

import (
	"fmt"
	"io"
	"testing"
	"testing/synctest"

	"github.com/Eyevinn/moqlivemock/internal"
	"github.com/Eyevinn/moqlivemock/internal/pub"
	"github.com/Eyevinn/moqlivemock/internal/testconn"
	"github.com/Eyevinn/moqtransport"
	"github.com/stretchr/testify/require"
)

// TestSVCPublish subscribes to every layer over a real MoQ session and checks
// what arrives: the layer's bytes, its priority and its LOC properties.
func TestSVCPublish(t *testing.T) {
	asset, err := internal.LoadAsset("../assets/testsvc", 1, 1)
	require.NoError(t, err)
	catalog, err := asset.GenLOCCatalogEntry(0)
	require.NoError(t, err)
	ns := []string{"mlm", "msf", "clear"}

	synctest.Test(t, func(t *testing.T) {
		sConn, cConn := testconn.Pair()
		h := &pub.Handler{
			Namespaces: []pub.NamespaceEntry{{Namespace: ns, Catalog: catalog, Packaging: "loc"}},
			Asset:      asset,
			Logfh:      io.Discard,
		}
		go h.Handle(t.Context(), sConn)
		session := &moqtransport.Session{Implementation: "mlm-test-svc"}
		require.NoError(t, session.Run(t.Context(), cConn))

		var tracks []*moqtransport.RemoteTrack
		for id := range 3 {
			track, err := session.Subscribe(t.Context(), ns, fmt.Sprintf("video/s%d", id))
			require.NoError(t, err)
			tracks = append(tracks, track)
		}

		// One group of 25 frames plus the start of the next.
		for frame := range 30 {
			var timestamp, group uint64
			for id, track := range tracks {
				obj, err := track.ReadObject(t.Context())
				require.NoError(t, err)
				require.EqualValues(t, frame%25, obj.ObjectID)
				require.EqualValues(t, pub.VideoPriority+id, obj.Priority)

				layer := asset.GetLOCTrackByName(fmt.Sprintf("video/s%d", id))
				origNr := (obj.GroupID*25 + obj.ObjectID) % uint64(len(layer.ContentTrack.Samples))
				require.Equal(t, layer.SpatialLayer.Samples[origNr], obj.Payload)

				require.Len(t, obj.Properties, 2)
				props := map[uint64]moqtransport.KeyValuePair{}
				for _, p := range obj.Properties {
					props[p.Type] = p
				}
				flags := byte(0xc0) // start and end of frame
				if obj.ObjectID == 0 {
					flags = 0xe0 // and independent
				}
				require.Equal(t, []byte{flags, byte(id)}, props[0x09].ValueBytes)

				// Layers of one frame share group, object and timestamp.
				if id == 0 {
					timestamp, group = props[0x10].ValueVarInt, obj.GroupID
				}
				require.Equal(t, timestamp, props[0x10].ValueVarInt)
				require.Equal(t, group, obj.GroupID)
			}
		}
		shutdown(sConn, cConn)
	})
}
