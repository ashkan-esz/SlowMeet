package media

import (
	"testing"

	pion "github.com/pion/webrtc/v4"
)

// An audio publication that is swapped (same codec, fresh track) must not ask
// its publisher for a keyframe: a PLI aimed at an audio SSRC is meaningless,
// and the publisher answers it with nothing useful. No retry series may be
// scheduled and no PLI written.
func TestAudioSwapDoesNotRequestKeyFrame(t *testing.T) {
	t.Parallel()
	router, pub := newVideoKeyFrameRetryPublication(t, "receiver")
	pub.role = SourceRoleAudio
	pub.key = "publisher/audio"
	router.mu.Lock()
	delete(router.pubs, "publisher/camera")
	router.pubs[pub.key] = pub
	router.mu.Unlock()
	pub.tracks = map[string]*publicationTarget{"receiver": newPublicationTarget(nil, 1)}
	pub.tracks["receiver"].needsNegotiationKeyFrame.Store(true)
	pub.remote = &pion.TrackRemote{}

	router.requestReplacementKeyFrame(pub)

	router.mu.RLock()
	scheduled := len(router.videoKeyFrameRetries)
	router.mu.RUnlock()
	if scheduled != 0 {
		t.Fatalf("audio swap scheduled %d video keyframe retries, want none", scheduled)
	}
	if last := pub.lastKeyFrameRequest.Load(); last != 0 {
		t.Fatalf("audio swap wrote a PLI (lastKeyFrameRequest = %d), want none", last)
	}
	if pub.tracks["receiver"].needsNegotiationKeyFrame.Load() {
		t.Fatal("a migrated audio target kept its flag after the swap")
	}
}
