package internal

import (
	"fmt"

	"github.com/Eyevinn/mp4ff/av1"
	"github.com/Eyevinn/mp4ff/mp4"
)

// locFrameMarkingOverheadBytes is the wire cost of the LOC Video Frame Marking
// property on every SVC object: delta-encoded property ID, length, two octets.
const locFrameMarkingOverheadBytes = 4

// AV1SpatialLayer is one spatial layer of an AV1 SVC track. Samples holds the
// layer's OBUs of every temporal unit, indexed like ContentTrack.Samples.
type AV1SpatialLayer struct {
	SpatialID byte
	Width     uint32
	Height    uint32
	Samples   [][]byte
	totalSize uint64
}

// LOCTrack is a content track as the LOC catalog names it: the whole track, or
// one spatial layer of it when SpatialLayer is set.
type LOCTrack struct {
	ContentTrack *ContentTrack
	SpatialLayer *AV1SpatialLayer
}

// av1LayerTrackName is the LOC track name of a spatial layer, e.g. "video/s1".
func av1LayerTrackName(contentTrack string, spatialID byte) string {
	return fmt.Sprintf("%s/s%d", contentTrack, spatialID)
}

// GetLOCTrackByName resolves a LOC catalog track name, including the spatial
// layers of AV1 SVC tracks. It returns nil when there is no such track.
func (a *Asset) GetLOCTrackByName(name string) *LOCTrack {
	if ct := a.GetTrackByName(name); ct != nil {
		return &LOCTrack{ContentTrack: ct}
	}
	for _, ag := range a.AltGroups {
		for _, ct := range ag.Tracks {
			ad, ok := ct.SpecData.(*AV1Data)
			if !ok {
				continue
			}
			for i := range ad.spatialLayers {
				if name == av1LayerTrackName(ct.Name, ad.spatialLayers[i].SpatialID) {
					return &LOCTrack{ContentTrack: &ct, SpatialLayer: &ad.spatialLayers[i]}
				}
			}
		}
	}
	return nil
}

// genLOCSVCTracks returns one catalog track per spatial layer, each depending
// on the layer below it. The layers carry no altGroup: they are parts of one
// rendition that are decoded together, not alternates to choose one from.
func genLOCSVCTracks(ct *ContentTrack, ad *AV1Data, renderGroup int) []Track {
	frameRate := float64(ct.TimeScale) / float64(ct.SampleDur)
	tracks := make([]Track, 0, len(ad.spatialLayers))
	for i := range ad.spatialLayers {
		layer := &ad.spatialLayers[i]
		track := Track{
			Name:        av1LayerTrackName(ct.Name, layer.SpatialID),
			Packaging:   "loc",
			IsLive:      true,
			Role:        "video",
			RenderGroup: &renderGroup,
			SpatialID:   Ptr(int(layer.SpatialID)),
			Codec:       ad.Codec(),
			Framerate:   Ptr(frameRate),
			Bitrate:     Ptr(calcAV1SpatialLOCBitrate(ct, ad, layer)),
			Width:       Ptr(int(layer.Width)),
			Height:      Ptr(int(layer.Height)),
			Language:    ct.Language,
		}
		if layer.SpatialID > 0 {
			track.Dependencies = []string{av1LayerTrackName(ct.Name, layer.SpatialID-1)}
		}
		tracks = append(tracks, track)
	}
	return tracks
}

// calcAV1SpatialLOCBitrate is the wire bitrate of one spatial layer alone,
// without the layers it depends on. It mirrors calcLOCBitrate.
func calcAV1SpatialLOCBitrate(ct *ContentTrack, ad *AV1Data, layer *AV1SpatialLayer) int {
	if ct.Duration == 0 || ct.TimeScale == 0 || ct.SampleDur == 0 {
		return 0
	}
	totalBytes := layer.totalSize +
		uint64(len(layer.Samples))*(locObjectOverheadBytes+locFrameMarkingOverheadBytes)
	if layer.SpatialID == 0 {
		for i := range ct.Samples {
			if ct.Samples[i].IsSync() {
				totalBytes += uint64(len(ad.GenLOCVideoConfig()))
			}
		}
	}
	return int(8 * float64(totalBytes) * float64(ct.TimeScale) / float64(ct.Duration))
}

// splitAV1SpatialLayers splits every temporal unit into its spatial layers. It
// returns nil when the track has a single layer. Each temporal unit must hold
// exactly one frame per layer, and temporal layers are not supported.
func splitAV1SpatialLayers(samples []mp4.FullSample, sh *av1.SequenceHeader) ([]AV1SpatialLayer, error) {
	maxSpatialID := byte(0)
	spatial := false
	for sampleNr := range samples {
		obus, err := av1.SplitOBUs(samples[sampleNr].Data)
		if err != nil {
			return nil, fmt.Errorf("sample %d: %w", sampleNr, err)
		}
		for _, obu := range obus {
			if isAV1FrameOBU(obu.Header.Type) && obu.Header.ExtensionFlag && obu.Header.SpatialID > 0 {
				spatial = true
				maxSpatialID = max(maxSpatialID, obu.Header.SpatialID)
			}
		}
	}
	if !spatial {
		return nil, nil
	}

	layers := make([]AV1SpatialLayer, int(maxSpatialID)+1)
	for i := range layers {
		layers[i].SpatialID = byte(i)
		layers[i].Samples = make([][]byte, len(samples))
	}
	decoder, err := av1.NewFrameHeaderDecoder(sh)
	if err != nil {
		return nil, err
	}

	for sampleNr := range samples {
		obus, err := av1.SplitOBUs(samples[sampleNr].Data)
		if err != nil {
			return nil, fmt.Errorf("sample %d: %w", sampleNr, err)
		}
		seenFrame := make([]bool, len(layers))
		payloads := make([][]byte, len(layers))
		for obuNr, obu := range obus {
			spatialID := byte(0)

			if obu.Header.ExtensionFlag && obu.Header.Type != av1.OBUSequenceHeader &&
				obu.Header.Type != av1.OBUTemporalDelimiter {
				spatialID = obu.Header.SpatialID
			}
			if int(spatialID) >= len(layers) {
				return nil, fmt.Errorf("sample %d OBU %d: spatial ID %d exceeds maximum %d",
					sampleNr, obuNr, spatialID, maxSpatialID)
			}
			if isAV1LayerOBU(obu.Header.Type) && obu.Header.TemporalID != 0 {
				return nil, fmt.Errorf("sample %d OBU %d: temporal ID %d is unsupported",
					sampleNr, obuNr, obu.Header.TemporalID)
			}
			if isAV1FrameOBU(obu.Header.Type) {
				if seenFrame[spatialID] {
					return nil, fmt.Errorf("sample %d: duplicate frame for spatial ID %d", sampleNr, spatialID)
				}
				seenFrame[spatialID] = true
				fh, err := decoder.ParseFrameHeader(obu.Header.TemporalID, spatialID, obu.Payload)
				if err != nil {
					return nil, fmt.Errorf("sample %d OBU %d spatial ID %d: %w", sampleNr, obuNr, spatialID, err)
				}
				layers[spatialID].Width = max(layers[spatialID].Width, fh.FrameWidth)
				layers[spatialID].Height = max(layers[spatialID].Height, fh.FrameHeight)
			}
			payloads[spatialID] = append(payloads[spatialID], obu.Encode()...)
		}
		for spatialID := range layers {
			if !seenFrame[spatialID] {
				return nil, fmt.Errorf("sample %d: missing frame for spatial ID %d", sampleNr, spatialID)
			}
			layers[spatialID].Samples[sampleNr] = payloads[spatialID]
			layers[spatialID].totalSize += uint64(len(payloads[spatialID]))
		}
	}
	for i := range layers {
		if layers[i].Width == 0 || layers[i].Height == 0 {
			return nil, fmt.Errorf("spatial ID %d has no coded dimensions", i)
		}
	}
	return layers, nil
}

func isAV1FrameOBU(t av1.OBUType) bool {
	return t == av1.OBUFrame || t == av1.OBUFrameHeader
}

func isAV1LayerOBU(t av1.OBUType) bool {
	switch t {
	case av1.OBUFrame, av1.OBUFrameHeader, av1.OBUTileGroup, av1.OBURedundantFrameHeader:
		return true
	default:
		return false
	}
}
