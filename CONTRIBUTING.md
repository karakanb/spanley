# Contributing to Tracey

Contributions target the `main` branch through pull requests. Keep changes scoped, preserve backward compatibility for API and CLI flags, and run the quality gates below before opening a pull request.

## Local Toolchain

Install the following runtimes before building or running tests locally.

- Go 1.24 or newer for `client/`
- Go 1.27 for `server/`
- Node 24 for frontend assets in `server/` and Astro Starlight documentation in `docs/`
- PostgreSQL 16 with an isolated local development role that holds the `CREATEDB` privilege
- Helm v3 for chart validation and packaging

## Configure the Development Environment

Install server frontend dependencies and create `server/.env` from `server/.env.example`.

```bash
(cd server && npm ci)
cp server/.env.example server/.env
```

Set `APP_KEY` and `DATABASE_URL` in `server/.env` so they point to your local PostgreSQL 16 role. Production builds never seed default data or ship default credentials, so keep local test fixtures isolated to development and test environments.

## Build and Run Locally

Build the client binary (`bin/tracey`), server binary (`bin/tracey-server`), and compiled web assets (`server/public/build`) from the repository root.

```bash
make build
```

Run the server from inside `server/` so it resolves configuration and static assets relative to that directory.

```bash
cd server
../bin/tracey-server migrate --force
../bin/tracey-server serve --host 127.0.0.1 --port 8000
```

Preview the Astro Starlight documentation site locally with Node 24.

```bash
cd docs
npm ci
npm run dev
```

## Quality Gates

Run the relevant checks from the repository root before submitting a pull request.

```bash
make test
make docs-build
make chart-test
scripts/package.sh 0.1.0
```

- `make test` runs the server and client test suites against PostgreSQL 16 using `server/.env`.
- `make docs-build` builds static documentation into `docs/dist` and runs link validation. The default `DOCS_BASE` is `/tracey`, and custom hosting can set `DOCS_BASE=/` alongside `DOCS_SITE`.
- `make chart-test` lints and renders the Helm chart under `charts/tracey/`.
- `scripts/package.sh 0.1.0` verifies cross-compilation of client binaries, Helm chart packaging into `dist/0.1.0/`, and `SHA256SUMS` generation.

## Release Workflow Notes

The release workflow in `.github/workflows/release.yml` runs CI before packaging and signing assets.

- Private prerelease tags such as `v0.1.0-rc.1` generate an ephemeral signing key (`rehearsal.pub`) for rehearsal testing only and never publish to public Sigstore services.
- Public stable tags `vX.Y.Z` pushed from `main` sign every client binary, the Helm chart `.tgz`, and `SHA256SUMS` with individual Cosign 3 keyless `.sigstore.json` bundles, verify each bundle before publishing the GitHub Release, and publish signed `linux/amd64` and `linux/arm64` images to `ghcr.io/karakanb/tracey`.

## Pull Request Checklist

1. Branch from `main` and keep commits focused on a single change.
2. Update relevant pages under [docs/src/content/docs/](docs/src/content/docs/development.md) when changing CLI flags, environment variables, or deployment defaults.
3. Confirm no secrets, local `.env` files, or rehearsal keys are committed.
4. Verify Apache-2.0 headers and attribution requirements in [LICENSE](LICENSE) and [NOTICE](NOTICE) remain intact.
