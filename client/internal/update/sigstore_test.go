package update

import (
	"context"
	"io"
	"net/http"
	"os"
	"testing"
)

// TestSigstoreVerifierOnPublishedRelease checks real signatures from the v0.0.1 release. It needs network
// access to GitHub and Sigstore, so it only runs with SPANLEY_NETWORK_TESTS=1.
func TestSigstoreVerifierOnPublishedRelease(t *testing.T) {
	if os.Getenv("SPANLEY_NETWORK_TESTS") == "" {
		t.Skip("set SPANLEY_NETWORK_TESTS=1 to verify a published release")
	}
	const version = "0.0.1"
	base := "https://github.com/karakanb/spanley/releases/download/v" + version + "/spanley-" + version + "-linux-amd64"
	artifact, bundle := fetch(t, base), fetch(t, base+".sigstore.json")
	verify := SigstoreVerifier(t.TempDir())
	ctx := context.Background()

	if err := verify(ctx, artifact, bundle, DefaultRepo, version); err != nil {
		t.Fatalf("genuine release rejected: %v", err)
	}
	tampered := append([]byte{}, artifact...)
	tampered[len(tampered)/2] ^= 0xff
	if verify(ctx, tampered, bundle, DefaultRepo, version) == nil {
		t.Error("tampered binary accepted")
	}
	if verify(ctx, artifact, bundle, DefaultRepo, "0.0.2") == nil {
		t.Error("signature accepted for a different release tag")
	}
	if verify(ctx, artifact, bundle, "someone/else", version) == nil {
		t.Error("signature accepted for a different repository")
	}
}

func fetch(t *testing.T, url string) []byte {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
