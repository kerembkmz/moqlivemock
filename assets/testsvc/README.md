# AV1 spatial-SVC test asset

`video.mp4` is a 10-second, 25 fps, 1280x720 fragmented MP4 containing one
combined AV1 spatial-SVC stream. Each of its 250 temporal-unit samples contains
three spatial layers:

| Spatial ID | Encoded size | Cumulative target |
|-----------:|-------------:|------------------:|
| 0 | 320x180 | 150 kbps |
| 1 | 640x360 | 450 kbps |
| 2 | 1280x720 | 900 kbps |

The stream has one temporal layer and a one-second keyframe interval. Each
sample is its own MP4 fragment (timescale 12800, duration 512). Loading this
asset causes the LOC catalog to expose `video/s0`, `video/s1`, and `video/s2`;
CMSF keeps the combined `video` track.

The encoder script (libaom's `svc_encoder_rtc` plus an MP4 packer) is not in this
repository; it lives in `utils/contentgen` of the `moqlivemock-svc` fork. The
bundled `mlmsub` does not merge the layer tracks.
