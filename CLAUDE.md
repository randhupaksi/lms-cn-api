# Citra Negara LMS API

The complete backend guidance is in [AGENTS.md](./AGENTS.md).

@AGENTS.md

Important references:

- Workspace rules: [../AGENTS.md](../AGENTS.md)
- API documentation map: [docs/INDEX.md](./docs/INDEX.md)
- Architecture: [docs/ARCHITECTURE.md](./docs/ARCHITECTURE.md)
- Workflow: [../docs/DEVELOPMENT.md](../docs/DEVELOPMENT.md)

Summary:

- Go 1.25.5 + Gin + GORM/MySQL.
- Pragmatic modular monolith: handler → service → repository.
- Implemented modules cover auth, users, academics, examinations, grading,
  results, monitoring/audit, materials, assignments, analytics, and governance.
- The school has six fixed roles, including principal and curriculum staff.
- Student and examination data are confidential.
- Validate ownership and authorization in the API.
- Before handoff: follow the CI gate in `AGENTS.md`, including disposable-MySQL
  integration checks. Report failed, skipped, or unavailable checks as not
  verified. Never commit or push.
