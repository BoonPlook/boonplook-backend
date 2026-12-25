# AI Instructions: Generate Dockerfile + docker-compose.yml for Portainer + Nginx Proxy Manager

> **For the user:** attach this file to your AI assistant (ChatGPT, Claude, Cursor, Copilot, etc.) together with your project, then say:
> "Read AI-DEPLOY-INSTRUCTIONS.md and create the Dockerfile, .dockerignore, and docker-compose.yml for my project. Project name: `<project>`."
>
> - `<project>`: a short lowercase slug for your app (letters, digits, hyphens; e.g. `smartfix`, `api-x`, `billing`).
> - Network: by default the shared external Docker network **`user-app-net`** (already connected to Nginx Proxy Manager). Only if the admin explicitly assigned you a different network (e.g. `ajm-net`, `proj67-net`), replace `user-app-net` with that name everywhere.
> - Check the result against section 6 before you push.

---

## 1. Role and goal (for the AI)

You are preparing an application for deployment as a **Portainer Git stack** on a shared Docker host fronted by **Nginx Proxy Manager (NPM)**. Produce:

1. `Dockerfile` (one per service, in that service's folder)
2. `.dockerignore`
3. `docker-compose.yml` at the repository root
4. A short summary for the user: for each service that needs external access, its `container_name` and internal port (the user sends this to the admin after deploying so the admin can configure Nginx Proxy Manager and the domain).

Inspect the project first (language, framework, entrypoint, build output, port, env vars it reads — including checking `.env` / `.env.example` for variable names, without copying secret values). Do not guess paths; if something is ambiguous, ask the user.

## 2. Platform & deployment workflow

- **Before deploy:** the admin creates your Portainer user and environment. Apps join the shared external Docker network **`user-app-net`**, which is already connected to Nginx Proxy Manager (unless the admin assigned you a different network).
- **Deploy:** Docker Engine with Compose v2, deployed by Portainer from a Git repository (`Stacks → Add stack → Repository`; Portainer runs `docker compose up -d --build`).
- **After deploy:** send the admin each public service's `container_name` and internal port. The admin configures the domain and HTTPS in Nginx Proxy Manager.
- **Traffic flow:** `Internet → Nginx Proxy Manager (HTTPS/TLS) → Docker network (user-app-net) → http://<container_name>:<port>`.
- The app itself must speak **plain HTTP** inside `user-app-net` (TLS is handled by Nginx Proxy Manager).
- Secrets and config values are entered in Portainer's **Environment variables** box and passed to compose as `${VAR}`.

## 3. Required rules (for Portainer + NPM)

1. **No `ports:` (do not publish host ports).** All public traffic enters through Nginx Proxy Manager over `user-app-net`. (`expose:` is allowed but unnecessary.)
2. **Join the external network `user-app-net`:** every service that Nginx Proxy Manager must reach joins:
   ```yaml
   networks:
     user-app-net:
       external: true
   ```
3. **Predictable, unique names:** set `container_name: <project>-<service>` (e.g. `myapp-api`, `myapp-web`) so Nginx Proxy Manager can route by container name without colliding with other stacks on the host. Prefix named volume `name:` values with `<project>-` as well.
4. **No bind mounts or host-level privileges:** do not use host bind mounts (`./x:/y`, `/host/path:/y`, `docker.sock`), `network_mode: host`, `pid: host`, `ipc: host`, `userns_mode: host`, `privileged: true`, `cap_add`, `devices`, or `sysctls`. Non-admin Portainer environments block bind mounts and privileged containers by default; use **named volumes** for persistent files instead.
5. **Listen on `0.0.0.0:<PORT>`**, never `localhost`/`127.0.0.1`, so Nginx Proxy Manager can connect over `user-app-net`. Read the port from env (e.g. `PORT` or whatever variable the project uses in `.env`, such as `SERVER_PORT`) with a sensible default, and match that exact variable name in `docker-compose.yml`.
6. **No hardcoded env values or secrets in the repo.** Every variable under `environment:` in `docker-compose.yml` must read from `${VAR}` (no real secrets in Dockerfile, compose, or committed `.env`).
7. **Database:** prefer an external database via `DATABASE_URL` (such as the host's shared Postgres at `<network_gateway>:5432`, i.e. the gateway of the network, which is `172.27.0.1:5432` on `user-app-net`, or a managed database like Supabase) unless the user explicitly asks to run a DB container in this stack. If a DB container is included, do not publish `ports:`, use a named volume (`<project>-db-data`), and keep it on an internal stack network (it does not need to join `user-app-net`).
8. **Restart policy & health endpoint:** set `restart: unless-stopped`. Provide a health endpoint (`GET /health` → 200) and a `healthcheck` in compose when the image has a tool to run it (distroless images have no shell/curl: skip the compose healthcheck for those, but still implement `/health` in the app).
9. **Recommended container defaults:** use multi-stage builds with pinned major base image versions (no `latest`), and run as a non-root user. Resource limits (`mem_limit`, `cpus`) are optional — add them only if the user requests specific caps.
10. **Do NOT include `security_opt`** (such as `no-new-privileges:true`) in `docker-compose.yml`. Portainer disables `security_opt` for non-admin users (e.g. `ajm`, `proj67`) and rejects the stack deployment with "stack config file is invalid: security-opt setting disabled for non administrator users".

## 4. Templates

### 4.1 Go (Gin / net/http) — reference

Code requirements (tell the user if missing):
```go
port := os.Getenv("PORT"); if port == "" { port = "8080" }
r.SetTrustedProxies([]string{"172.16.0.0/12"}) // Gin: trust Docker bridge networks where NPM lives
r.GET("/health", func(c *gin.Context){ c.JSON(200, gin.H{"status":"ok"}) })
r.Run("0.0.0.0:" + port)
```

`Dockerfile`:
```dockerfile
FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# set the package path to where package main lives (e.g. ./cmd/api or .)
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/api
RUN mkdir -p /out/uploads

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/app /app/app
COPY --from=build --chown=nonroot:nonroot /out/uploads /app/uploads
ENV PORT=8080
USER nonroot:nonroot
ENTRYPOINT ["/app/app"]
```
- If the project uses CGO (e.g. `mattn/go-sqlite3`), use `CGO_ENABLED=1`, build on `golang:1.23-bookworm`, and run on `gcr.io/distroless/base-debian12:nonroot`. Prefer a pure-Go driver instead.
- Match the Go version to `go.mod`.
- Remove the `uploads` lines if the app stores no files.

### 4.2 Node.js (Express) — runtime pattern

Check first: `package-lock.json` must be committed (`npm ci` fails without it; if the project uses pnpm or yarn, use that package manager's lockfile and frozen install instead). Use the entry from the `start` script in `package.json` and the output folder from `tsconfig.json` (`outDir`). If the app is TypeScript and has no build script, run it with a runtime such as `tsx`, which must then be in `dependencies`.

`Dockerfile`:
```dockerfile
FROM node:22-alpine AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY . .
RUN npm run build                 # skip if the app is plain JavaScript

FROM node:22-alpine AS runtime
WORKDIR /app
ENV NODE_ENV=production
COPY package.json package-lock.json ./
RUN npm ci --omit=dev --no-audit --no-fund && npm cache clean --force
COPY --from=build /app/dist ./dist
USER node
CMD ["node", "dist/index.js"]     # or the real entry
```
- Every package that production code imports (including `dotenv`) must be in `dependencies`, not `devDependencies`, because the runtime stage installs with `--omit=dev`. Check this and tell the user if a package must be moved.
- Native addons (e.g. `better-sqlite3`, `bcrypt`) must be installed inside the Linux build container, not copied from a developer's machine; `.dockerignore` must exclude `node_modules`. If no prebuilt binary exists for the image, add build tools in the build stage only (`apk add --no-cache --virtual .build python3 make g++`, then `apk del .build`).
- Healthcheck may use `wget -qO- http://127.0.0.1:$PORT/health`.

#### 4.2.1 Node.js with Prisma

Inspect before writing the Dockerfile:
- **Prisma major version** (`prisma` / `@prisma/client` in `package.json`): Prisma 7 uses `prisma.config.ts` at the project root and needs a driver adapter (e.g. `@prisma/adapter-pg`, `@prisma/adapter-better-sqlite3`); Prisma 6 and older keep `url = env("DATABASE_URL")` in `schema.prisma`.
- **Generator** in `prisma/schema.prisma`: `provider = "prisma-client-js"` generates into `node_modules/.prisma/client` by default; `provider = "prisma-client"` (Prisma 7) requires an `output` folder (e.g. `../src/generated/prisma`). A custom `output` is often listed in `.gitignore`, so it is not in the repository and must be generated during the image build.
- **Database provider** (`postgresql`, `mysql`, `sqlite`, ...), **migrations** (`prisma/migrations/`), and the start command.

Rules:
1. `npm install` and `npx prisma generate` from a README are done **inside the image build**, never by hand on the server. Use `npm ci` (same result as `npm install` with a committed lockfile), then `npx prisma generate`, then the build (`npm run build`). `prisma generate` does not connect to the database.
2. Copy `prisma/` and, if present, `prisma.config.ts` before running `npx prisma generate`. `prisma.config.ts` may import `dotenv/config`, so `dotenv` must be installed in the build stage.
3. If `prisma generate` fails because `DATABASE_URL` is missing (e.g. `prisma.config.ts` reads it), set a harmless placeholder **only for that build step**: `RUN DATABASE_URL="postgresql://placeholder:placeholder@localhost:5432/placeholder" npx prisma generate` (match the provider's URL scheme). Never put a real database URL in the Dockerfile.
4. `node:*-alpine` images do not include OpenSSL; add `RUN apk add --no-cache openssl` in the stages where Prisma runs, or use `node:22-bookworm-slim`.
5. The generated client must exist in the **runtime** image:
   - default output: `npm ci --omit=dev` in the runtime stage does not generate it, so copy `node_modules/.prisma` and `node_modules/@prisma/client` from the build stage;
   - custom `output` under `src/`: if `tsconfig.json` compiles it (`include` covers it), it ends up in the build output (e.g. `dist/generated/prisma`) and copying `dist` is enough; otherwise copy the generated folder to the same path the compiled code imports;
   - custom `output` outside `src/` (e.g. `../generated/prisma`): copy that folder to the same path in the runtime stage.
6. Keep `prisma/` (schema and migrations) in the runtime image if migrations are run from the container.
7. `prisma` (the CLI) is often a devDependency; if migrations run from the runtime container, it must be in `dependencies`. Check with `npm ls prisma --omit=dev` inside the image.

`Dockerfile` (TypeScript, Prisma with custom `output` under `src/` that `tsc` compiles):
```dockerfile
FROM node:22-alpine AS build
WORKDIR /app
RUN apk add --no-cache openssl
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY . .
RUN npx prisma generate
RUN npm run build

FROM node:22-alpine AS runtime
WORKDIR /app
RUN apk add --no-cache openssl
ENV NODE_ENV=production
COPY package.json package-lock.json ./
RUN npm ci --omit=dev --no-audit --no-fund && npm cache clean --force
COPY --from=build --chown=node:node /app/dist ./dist
COPY --chown=node:node prisma ./prisma
COPY --chown=node:node prisma.config.ts ./prisma.config.ts   # only if the project has it (Prisma 7)
# If the repo ships a database file or backup the app reads (e.g. SQLite), copy it here too.
# Default client output instead: COPY --from=build /app/node_modules/.prisma ./node_modules/.prisma
#                                COPY --from=build /app/node_modules/@prisma/client ./node_modules/@prisma/client
USER node
CMD ["node", "dist/server.js"]     # or the real entry from the start script
```

**Migrations (database schema):**
- Apply migrations deliberately at deploy time with `npx prisma migrate deploy` (e.g. a one-off `docker compose run --rm <service> npx prisma migrate deploy`, or ask the admin). Do not run it implicitly on every container start unless the user asks for it.
- Never run `prisma migrate dev`, `prisma migrate reset`, or `prisma db push --accept-data-loss` / `--force-reset` against a real or shared database: they can drop data.
- If the database already has tables but the repo has no `prisma/migrations/`, do not create migrations against it; tell the user so they can decide (e.g. baseline the existing schema). Do not run `prisma db push` on it.
- `migrate deploy` needs the real `DATABASE_URL`, the `prisma` CLI, `prisma/schema.prisma`, `prisma/migrations/`, and `prisma.config.ts` if present.

**SQLite (`provider = "sqlite"`):** the database is a file inside the container (e.g. `DATABASE_URL="file:./app.db"`, relative to the working directory). Keep it on a **named volume mounted on a dedicated folder** (e.g. `/app/data`, with `DATABASE_URL` pointing to `file:/app/data/app.db`), not on `/app`, and make sure that folder and the file are writable by the non-root user (the directory must be writable too, for SQLite journal files). If the repository ships an initial database file or a backup file the app reads, copy it into the image; a new named volume is initialized with the image's content of that folder. Do not list `*.db` in `.dockerignore` if the app needs those files. Files in the container outside a volume are lost when the container is recreated. Other providers (Postgres, MySQL) use the external database as in rule 7 of section 3.

### 4.3 Next.js / Nuxt
Next.js: `output: "standalone"`, run `node server.js` as user `node`, `HOSTNAME=0.0.0.0`, `PORT=3000`. Nuxt: run `.output/server/index.mjs`, `HOST=0.0.0.0`, `PORT=3000`. `NEXT_PUBLIC_*` / public runtime values needed at build time go in `build.args`.

### 4.4 `docker-compose.yml`
```yaml
services:
  api:
    build:
      context: ./backend          # folder containing the Dockerfile
    container_name: <project>-api
    restart: unless-stopped
    environment:
      PORT: ${PORT}
      GIN_MODE: ${GIN_MODE}
      DATABASE_URL: ${DATABASE_URL}
      JWT_SECRET: ${JWT_SECRET}
      CORS_ORIGINS: ${CORS_ORIGINS}
    volumes:
      - uploads:/app/uploads      # only if the app stores files
    networks:
      - user-app-net

volumes:
  uploads:
    name: <project>-uploads

networks:
  user-app-net:
    external: true
```
**Frontend + backend in one repo:** put them in `backend/` and `frontend/`, each with its own Dockerfile, and add a second service `<project>-web` (on `user-app-net`) to the same compose file. The simplest Nginx Proxy Manager routing is **one domain**: `https://<domain>/` → `<project>-web:3000` and `https://<domain>/api` → `<project>-api:8080` (separate subdomains such as `api.<domain>` also work if you prefer — just tell the admin when requesting the domain). With single-domain routing:
- prefix all API routes with `/api` (Gin: `r.Group("/api")`), health at `/api/health`;
- browser/frontend code calls relative `/api/...` (same origin, no CORS needed); server-side code inside `user-app-net` may call `http://<project>-api:8080/api/...`;
- mobile apps (e.g. Flutter) are not deployed here; they call `https://<domain>/api`.

### 4.5 `.dockerignore`
```
.git
.github
.env
.env.*
node_modules
dist
src/generated
.next
.nuxt
.output
tmp
*.log
docker-compose*.yml
```

### 4.6 Local testing (optional, never committed into the main compose)
Create `docker-compose.local.yml`:
```yaml
services:
  api:
    ports: ["8080:8080"]
```
and run `docker network create user-app-net` once, then `docker compose -f docker-compose.yml -f docker-compose.local.yml up --build`. Add `docker-compose.local.yml` to `.gitignore` or keep it clearly local-only.

## 5. Output format (for the AI)

1. The full content of each file, with its path.
2. A table: service → `container_name` → internal port → health path (ready to send to the admin for Nginx Proxy Manager setup).
3. The list of environment variables the user must enter in Portainer (names only, no values).
4. Any code changes needed (listen address, `PORT`, `/health`, trusted proxies, CORS) as minimal diffs.

## 6. Self-check (AI must verify; user re-checks)

- [ ] No `ports:` anywhere in `docker-compose.yml`
- [ ] Every public service is on `user-app-net` (`external: true`), or on the different network the admin assigned
- [ ] No `network_mode: host`, `privileged`, `pid: host`, `ipc: host`, `cap_add`, `devices`, bind mounts, or `docker.sock`
- [ ] `container_name` and named volume `name:` values start with `<project>-`
- [ ] `restart: unless-stopped` on every service
- [ ] No `security_opt` (such as `no-new-privileges:true`) anywhere in `docker-compose.yml`
- [ ] App listens on `0.0.0.0:$PORT` and has `/health`
- [ ] Runs as non-root; base images pinned; multi-stage build
- [ ] Every `environment:` entry in `docker-compose.yml` uses `${VAR}` and no secret values are in any committed file
- [ ] Node.js: lockfile committed; production imports (e.g. `dotenv`) are in `dependencies`; `CMD` matches the real entry
- [ ] Prisma: `prisma/` (and `prisma.config.ts` if present) copied before `npx prisma generate`; `openssl` installed on alpine
- [ ] Prisma: generated client present in the runtime image (built and started the image to confirm it loads)
- [ ] Prisma: no real `DATABASE_URL` in the Dockerfile (build placeholder only if `generate` requires one)
- [ ] Prisma: schema changes use `prisma migrate deploy` only, run deliberately; no `migrate dev`, `migrate reset`, or `db push --accept-data-loss` on a real database
- [ ] Prisma: a database that already has tables but no `prisma/migrations/` is reported to the user, not migrated or pushed
- [ ] SQLite: database file on a named volume in a dedicated folder writable by the non-root user
