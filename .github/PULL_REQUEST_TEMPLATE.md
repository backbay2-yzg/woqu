## Summary

<!-- Briefly describe what this PR changes and why. -->

Fixes #(issue)

## Type of Change

- [ ] Bug fix (non-breaking change that fixes an issue)
- [ ] New feature (non-breaking change that adds functionality)
- [ ] Breaking change (fix or feature that alters existing behavior or config)
- [ ] Documentation update
- [ ] Refactor / Chore / CI

## Testing & Verification

<!-- Describe how you tested these changes. -->

- [ ] `cd backend && go vet ./... && go test -race ./...`
- [ ] `cd frontend && pnpm typecheck && pnpm test && pnpm build`
- [ ] `node scripts/sync-docs.mjs --check` (if `docs/index.html` was modified)
- [ ] Tested locally in browser / Docker (if UI or deployment changed)

## Checklist

- [ ] My code follows the conventions in [CONTRIBUTING.md](../CONTRIBUTING.md)
- [ ] I have added or updated tests covering my changes
- [ ] I have updated relevant documentation (`README.md`, `README_en.md`, `docs/*`) if applicable
- [ ] No secrets, local `data/`, or compiled binaries are included in this PR
