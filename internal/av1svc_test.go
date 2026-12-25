package internal

import (
	"fmt"
	"testing"

	"github.com/Eyevinn/mp4ff/av1"
	"github.com/stretchr/testify/require"
)

func loadSVCAsset(t *testing.T) (*ContentTrack, *Asset) {
	t.Helper()
	asset, err := LoadAsset("../assets/testsvc", 1, 1)
	require.NoError(t, err)
	ct := asset.GetTrackByName("video")
	require.NotNil(t, ct)
	return ct, asset
}

func TestSVCCatalog(t *testing.T) {
	_, asset := loadSVCAsset(t)

	cat, err := asset.GenLOCCatalogEntry(0)
	require.NoError(t, err)
	require.Len(t, cat.Tracks, 3)
	total := 0
	for i, size := range [][2]int{{320, 180}, {640, 360}, {1280, 720}} {
		tr := cat.Tracks[i]
		require.Equal(t, fmt.Sprintf("video/s%d", i), tr.Name)
		require.Equal(t, i, *tr.SpatialID)
		require.Equal(t, size, [2]int{*tr.Width, *tr.Height})
		require.Equal(t, 1, *tr.RenderGroup)
		require.Nil(t, tr.AltGroup, "layers are not alternates of each other")
		if i == 0 {
			require.Empty(t, tr.Dependencies)
		} else {
			require.Equal(t, []string{fmt.Sprintf("video/s%d", i-1)}, tr.Dependencies)
		}
		total += *tr.Bitrate
	}
	// The encoder's cumulative target for all three layers is 900 kbps.
	require.InDelta(t, 900_000, total, 100_000)

	// CMAF has no layers: the combined stream stays one track.
	cmaf, err := asset.GenCMAFCatalogEntry("mlm/cmsf/clear", ProtectionNone, 0)
	require.NoError(t, err)
	require.NotNil(t, cmaf.GetTrackByName("video"))
	require.Nil(t, cmaf.GetTrackByName("video/s0"))
}

// Put back together, the layers must be the original stream, byte for byte.
func TestSVCLayersReassemble(t *testing.T) {
	ct, asset := loadSVCAsset(t)

	layers := make([]*AV1SpatialLayer, 3)
	for i := range layers {
		lt := asset.GetLOCTrackByName(fmt.Sprintf("video/s%d", i))
		require.NotNil(t, lt)
		layers[i] = lt.SpatialLayer
	}
	require.Nil(t, asset.GetLOCTrackByName("video/s3"))

	for n := range ct.Samples {
		var got []byte
		for i, layer := range layers {
			got = append(got, layer.Samples[n]...)
			obus, err := av1.SplitOBUs(layer.Samples[n])
			require.NoError(t, err)
			for _, obu := range obus {
				if isAV1LayerOBU(obu.Header.Type) {
					require.EqualValues(t, i, obu.Header.SpatialID)
				}
			}
		}
		require.Equal(t, ct.Samples[n].Data, got, "sample %d", n)
	}
}

func TestSVCMissingLayerIsRejected(t *testing.T) {
	ct, asset := loadSVCAsset(t)
	sh, err := ct.SpecData.(*AV1Data).inInit.Moov.Trak.Mdia.Minf.Stbl.Stsd.Av01.Av1C.SequenceHeader()
	require.NoError(t, err)

	samples := append(ct.Samples[:0:0], ct.Samples[:3]...)
	samples[2].Data = asset.GetLOCTrackByName("video/s0").SpatialLayer.Samples[2]
	_, err = splitAV1SpatialLayers(samples, sh)
	require.ErrorContains(t, err, "sample 2: missing frame for spatial ID 1")
}

func TestSingleLayerAV1IsNotSplit(t *testing.T) {
	asset, err := LoadAsset("../assets/test10s", 1, 1)
	require.NoError(t, err)
	lt := asset.GetLOCTrackByName("video_400kbps_av1")
	require.NotNil(t, lt)
	require.Nil(t, lt.SpatialLayer)
	require.Empty(t, lt.ContentTrack.SpecData.(*AV1Data).spatialLayers)
}
