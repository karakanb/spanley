package update

import (
	"bytes"
	"context"
	"fmt"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	"github.com/sigstore/sigstore-go/pkg/tuf"
	"github.com/sigstore/sigstore-go/pkg/verify"
)

const githubActionsIssuer = "https://token.actions.githubusercontent.com"

// SigstoreVerifier checks the keyless Cosign signature the release workflow attaches to every asset: the
// signing certificate must come from release.yml running for that exact tag. This is the same check
// `cosign verify-blob` runs in install.sh. The Sigstore trusted root is fetched over TUF and cached in cacheDir.
func SigstoreVerifier(cacheDir string) func(ctx context.Context, artifact, bundleJSON []byte, repo, version string) error {
	return func(_ context.Context, artifact, bundleJSON []byte, repo, version string) error {
		var b bundle.Bundle
		if err := b.UnmarshalJSON(bundleJSON); err != nil {
			return fmt.Errorf("parse bundle: %w", err)
		}
		opts := tuf.DefaultOptions()
		opts.CachePath = cacheDir
		trusted, err := root.FetchTrustedRootWithOptions(opts)
		if err != nil {
			return fmt.Errorf("fetch Sigstore trusted root: %w", err)
		}
		verifier, err := verify.NewVerifier(trusted,
			verify.WithSignedCertificateTimestamps(1),
			verify.WithTransparencyLog(1),
			verify.WithObserverTimestamps(1))
		if err != nil {
			return err
		}
		identity := fmt.Sprintf("https://github.com/%s/.github/workflows/release.yml@refs/tags/v%s", repo, version)
		certID, err := verify.NewShortCertificateIdentity(githubActionsIssuer, "", identity, "")
		if err != nil {
			return err
		}
		_, err = verifier.Verify(&b, verify.NewPolicy(verify.WithArtifact(bytes.NewReader(artifact)), verify.WithCertificateIdentity(certID)))
		return err
	}
}
