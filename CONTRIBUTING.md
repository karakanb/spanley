# Contributing to Tracey

Thank you for contributing to Tracey! Both the **Laravel Go server** (`server/`) and the **Go client daemon** (`client/`) live in this monorepo.

## Development Workflow

1. Fork and clone the repository.
2. Start PostgreSQL locally and create `tracey`:
   ```bash
   createdb tracey
   ```
3. Run the full test suite before and after changes:
   ```bash
   make test
   ```
4. Format Go and TypeScript code:
   ```bash
   cd server && gofmt -w . && npm run check:fix
   cd ../client && gofmt -w .
   ```

## Adding a New Coding Agent Collector

1. Add a collector implementing `collectors.Collector` under `client/internal/collectors/`.
2. Register it in `client/internal/collectors/registry.go`.
3. Add the agent type constant in `server/models/trace.go` (`AllAgentTypes`, `IsValidAgentType`) and visual badge styling in `server/resources/js/lib/utils.ts` (`AGENT_META`).
4. Add incremental cursor unit tests in `client/internal/collectors/collectors_test.go`.

## License

By contributing to Tracey, you agree that your contributions will be licensed under the repository's Functional Source License (`LICENSE`).
