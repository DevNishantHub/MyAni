# MyAni

MyAni is a single-account anime tracker with a React frontend written in JavaScript and JSX, a Go API, and a PostgreSQL database. PostgreSQL stores your account, saved titles, watch statuses, and episode progress.

## Run locally

Install Go 1.26 or newer and Node.js 20.19 or 22.12 or newer. Start a local PostgreSQL database with Docker Compose, or set `DATABASE_URL` to an existing PostgreSQL database dedicated to MyAni. For Docker Compose, run this from the project root in PowerShell.

```powershell
$env:MYANI_POSTGRES_PASSWORD = Read-Host -MaskInput 'Choose a password for local PostgreSQL'
docker compose up -d --wait postgres
$myaniDbPassword = [Uri]::EscapeDataString($env:MYANI_POSTGRES_PASSWORD)
$env:DATABASE_URL = "postgresql://myani:${myaniDbPassword}@127.0.0.1:5432/myani?sslmode=disable"
Remove-Variable myaniDbPassword
```

Build the React frontend and start Go. The server creates the tables and initializes your login on the first run.

```powershell
npm --prefix frontend ci
npm --prefix frontend run build
$env:MYANI_EMAIL = Read-Host 'Email for your MyAni account'
$env:MYANI_PASSWORD = Read-Host -MaskInput 'Choose a password (12–72 UTF-8 bytes)'
go run .
```

Open [http://127.0.0.1:8080](http://127.0.0.1:8080) and sign in. In **Discover**, browse or search by title and narrow results by format and release year. Add a title with **+ Watchlist**. In **Watchlist**, use **Edit** to change status or progress, or **+1 episode** to log an episode. The last known episode marks a title **Completed**.

Later runs use the account in PostgreSQL. Keep `DATABASE_URL` set when starting Go. After stopping the first run, clear the owner setup variables from your shell.

```powershell
Remove-Item Env:MYANI_EMAIL, Env:MYANI_PASSWORD
```

## Develop the frontend

Keep the Go server running, then run `npm --prefix frontend run dev` in a second terminal. Open [http://127.0.0.1:5173](http://127.0.0.1:5173). Vite proxies `/api` to Go so the browser can use the same JWT cookie flow during development. Set `MYANI_API_TARGET` before launching Vite if Go listens on a different address.

For a production build, run `npm --prefix frontend run build`. Go serves `frontend/dist` and the API on the same origin. When deploying the compiled Go executable, include the built frontend directory and set `MYANI_FRONTEND_DIR` if its path differs from the default.

## Anime data

[Tenrai](https://api.tenrai.org/documentation/endpoints/anime) is a free, unofficial, read-only API for the public MyAnimeList catalog. MyAni calls its `/v1/anime` endpoint from Go for title search, sorting, and pagination. You can sort by popularity, catalog score, newest release, or title. The catalog API requires internet access and supports these requests without an API key. Titles you save remain available in your watchlist during a catalog outage.

## Configuration

| Variable | Default | Purpose |
| --- | --- | --- |
| `MYANI_ADDR` | `127.0.0.1:8080` | Server bind address |
| `DATABASE_URL` | | Required PostgreSQL connection string |
| `MYANI_FRONTEND_DIR` | `frontend/dist` | Built React frontend directory |
| `MYANI_EMAIL` | | Owner email during first-run setup |
| `MYANI_PASSWORD` | | Owner password during first-run setup |
| `MYANI_TRUST_PROXY` | `false` | Set to `true` only behind your own reverse proxy that sets `X-Forwarded-For` and `X-Forwarded-Proto`. Enables per-client sign-in limits and secure cookies |
| `MYANI_RESET_PASSWORD` | `false` | Set to `true` for one start, with `MYANI_PASSWORD`, to replace the password and end all sessions |
| `MYANI_SECURE_COOKIE` | `false` | Set to `true` when serving behind an HTTPS reverse proxy |
| `ANIMESCHEDULE_TOKEN` | | Optional AnimeSchedule application token to use its API in place of the public schedule feed |
| `MYANI_BACKUP_DIR` | `data/backups` | Location of scheduled JSON backups. Use `off` to disable automatic files. |
| `MYANI_MAL_TOKEN` | | Optional official MyAnimeList OAuth access token for read-only collection sync |
| `MYANI_KITSU_TOKEN` | | Optional Kitsu bearer token for titles the token can access |
| `MYANI_BANGUMI_TOKEN` | | Optional Bangumi bearer token for titles the token can access |

## Profile sharing and ownership

Open **Settings → Profile builder** to arrange and rename sections, choose a stacked or two-column layout, and select visible statuses and details. Sharing starts disabled. The unlisted link works for anyone who has it, and replacing or disabling it revokes the old link. Preview uses the public data projection, which omits private notes, contact details, reminders, and credentials.

**Settings → Data & sync** downloads a portable JSON backup and restores it into an empty MyAni library. The server also writes a local copy at startup and hourly, updating the current day's file. It also keeps the first copy of each day, and removes copies older than 30 days. Backups include episode and diary history, reading progress, settings, and fetched external libraries. Restore creates no public links or active sync connections. Reminder records are export-only because browser push subscriptions belong to a device.

Connect **Kitsu** with a numeric profile ID, **Bangumi** with a username, or **MyAnimeList** with a username and its application OAuth access token in the server environment. Connected accounts refresh about every 15 minutes while MyAni runs, and can be refreshed on demand. MyAni keeps the last successful copy and retains previously synced titles even if the provider removes them. **Copy to MyAni** creates a local entry when there is no matching title. Changes made in MyAni stay local. Backups omit provider passwords and OAuth tokens.

## Reading and custom animation

Use **Reading** to browse Manga, Manhwa, Manhua, and novel entries from Tenrai, or manually bookmark a webtoon or web novel with a source link. Every reading format has chapter counts, reading status, and a diary option. Use **Watchlist → Add donghua or indie web animation** to track animation outside the catalog with the existing episode tools. **Discover → Format → Web animation (ONA)** browses cataloged web releases.

## Franchises, episodes, and releases

Use **Grouped** in Discover or Watchlist to nest related releases, and **Split** to see each title individually. Grouping follows documented anime-to-anime relations from Tenrai and loads related titles around the current results. Individual releases retain separate watchlist entries.

Open **Episodes** from a saved title to log a Sub or Dub viewing, log repeat views, skip an episode, or reset it. Known filler and recap labels come from Tenrai. Repeated views and mixed audio tracks count once toward watched progress, and skipped episodes are tracked separately. The existing episode counter is preserved as previously logged progress with unknown audio. **+1 episode** finds the first unlogged, unskipped episode and uses the title’s preferred audio.

The **Schedule** page has separate Sub and English dub calendars from the public [AniSchedule feed](https://github.com/RockinChaos/AniSchedule). The Sub feed reflects the original airing timetable, so streaming availability can differ. A token from an [AnimeSchedule application](https://animeschedule.net/api/v3/documentation) switches to its timetable API. On a browser with Web Push support, enable notifications in **Settings** on localhost or an HTTPS deployment. Choose a default timezone there or change it in Schedule for that visit. A reminder uses the release time shown when you save it, or a time you enter in your device’s local timezone. Go must stay running to send reminders when they become due, including while the site’s tab is closed.

## Profile and defaults

Open **Settings** to edit your display name and save a theme, start page, browsing and watchlist defaults, audio for new entries, episode filler filter, and schedule defaults. PostgreSQL stores your defaults so they follow the account. Controls in Discover, Watchlist, Episodes, and Schedule let you change the current view. The audio selected for an individual title stays with that title. Each browser manages its own push subscription in Settings.

## Diary, ratings, and Planned queue

Use **Log watch** from a saved anime or **Log entry** in **Diary**. Each log has a date, notes, and an optional rating. The diary displays viewings in date order and compares each rating with the previous rated entry for the same title on a 10-point basis. Add manga and light novels manually under **Reading bookmarks**, where you can bookmark a title without logging a read.

Choose the default scale for each medium in **Settings**. Anime diary entries can also use a weighted preset for Story, Animation, Characters, Sound, and Enjoyment. The score is the sum of the category scores multiplied by their respective weights, divided by the sum of the weights. Diary entries retain the original scores and weights when you edit a preset.

In **Watchlist → Planned**, pinned titles appear first. Edit a title to assign a priority, pin it to **Up Next**, add moods, or record why you saved it. Planned filters work across the list before pagination. The same editor lets you mark an adaptation **Complete**, **Incomplete**, or **Unknown**, optionally with a reference link. Tenrai can link to source material. The coverage label records your assessment of that release.

The server hashes the password with bcrypt and issues a JWT in an HTTP-only cookie that expires after 24 hours. Signing out ends the session on every device. The Compose database uses a named volume. Use `pg_dump` to back up your collection and account.

```powershell
go test ./...
go vet ./...
go build .
```
