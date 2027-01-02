# YouTube Clone — Roadmap

Each mark was checked against the code on 31 December 2026.

## Legend
- ✅ Works
- 🚧 Partly there, the line says what is missing
- ⬜ Planned

---

## Phase 0 — Critical Bug Fixes ✅
- ✅ DB passwords come from env vars
- ✅ Duplicate package declarations in test files removed
- ✅ Compiled binaries removed from git
- ✅ `go.work` removed — services are independent modules

## Phase 1 — Backend Safety & Hardening 🚧
- ✅ Uploads work on a fresh install, and a video becomes ready on its own
- ✅ Title, description, category and visibility checked when video details are edited
- 🚧 Same checks on the first upload: only title and visibility so far
- ✅ Player blocked until transcoding is complete
- 🚧 Transcoded qualities are created but not served: the player always gets the original file
- ✅ Login and ownership checks on comments, playlists, plans, subscriptions, notifications and history
- 🚧 Private videos are hidden, but anyone who knows a file's address can still open the file itself
- ✅ Rate limit per IP address on the API gateway
- 🚧 Tests: access rules and uploads run against a real database, most other handlers are only tested for bad input

## Phase 2 — Frontend Navigation 🚧
- ✅ `/trending`, `/subscriptions`, `/notifications`, `/history`, `/playlists`, `/playlists/:id`
- 🚧 `/profile/:userId` always shows your own profile
- 🚧 Library, Watch Later and Liked Videos in the sidebar lead to the home page
- ⬜ `/history` and `/profile` ask signed-out visitors to sign in instead of loading forever

## Phase 3 — Backend API ✅
- ✅ `GET /api/videos/trending`
- ✅ `GET`, `POST /api/users/:id/subscriptions`, `DELETE /api/users/:id/subscriptions/:channel`
- ✅ `GET /api/users/:id/notifications`, `POST /api/users/:id/notifications/mark-all-read`
- ✅ `GET`, `POST /api/users/:id/history`
- ✅ Playlist create, read, update and delete, and adding and removing videos

## Phase 4 — Search & Discovery 🚧
- ✅ Search bar in the header, using `GET /api/videos?q=`
- ✅ Category filter on the home page
- ⬜ Search results page with its own address

## Phase 5 — User Experience 🚧
- ✅ Comments and replies
- 🚧 Like and dislike count every click, signed in or not. Planned: one per user
- ⬜ Subscribe button on the video page (the API is ready)
- ⬜ Create playlists and add videos to them in the frontend (the API is ready)
- ⬜ Avatar upload (a link to an image works)
- ⬜ Sign-ins that last longer than 24 hours
- ⬜ Real-time notifications: the WebSocket hub is written, but no route uses it

## Phase 6 — Admin & Observability 🚧
- 🚧 Admin service: has a JSON API for CMS, email templates, reports and a read-only moderation queue. It has no login and has not been checked since the upgrade to Symfony 8.1
- ⬜ Admin pages in the frontend
- 🚧 Tracing: only the API gateway sends traces
- ⬜ Application metrics and Grafana dashboards
- ⬜ Structured logging in the Go services
- 🚧 Every service has a health endpoint, but none checks its database
- ⬜ Docker Compose production config

## Phase 7 — Production Readiness 🚧
- 🚧 CI runs the Go and frontend tests and builds the images. The admin service has no tests
- 🚧 Versioned migrations run at startup in the video service. The other Go services still create their tables directly
- ⬜ HTTPS: the TLS code in the gateway is not used yet
- ⬜ CDN / object storage for video files (S3-compatible)
- ⬜ Automated deploy on merge to main
- ⬜ E2E tests (Playwright or Cypress)
