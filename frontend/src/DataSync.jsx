import { useEffect, useState } from "react";
import { EmptyState } from "./Views.jsx";
import { media } from "./ratings.js";

const providers = { mal: "MyAnimeList", kitsu: "Kitsu", bangumi: "Bangumi" };

function Connection({ config, request, onChange, onView }) {
  const [account, setAccount] = useState(config.account);
  const [enabled, setEnabled] = useState(config.enabled);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const path = `/sync/${config.provider}`;
  const dirty = account.trim() !== config.account || enabled !== config.enabled;

  async function run(action) {
    setBusy(true); setError(""); setNotice("");
    try { await action(); }
    catch (error) { setError(error.message); }
    finally { setBusy(false); }
  }

  return <form className="sync-connection" onSubmit={(event) => {
    event.preventDefault();
    run(async () => {
      await request(path, { method: "PUT", body: { account: account.trim(), enabled } });
      await onChange();
      setNotice("Connection saved.");
    });
  }}>
    <h3>{providers[config.provider]}</h3>
    <div className="settings-fields">
      <label className="setting-field">{config.provider === "kitsu" ? "Numeric Kitsu profile ID" : `${providers[config.provider]} username`}
        <input required maxLength={60} value={account} disabled={busy} inputMode={config.provider === "kitsu" ? "numeric" : undefined}
          onChange={(event) => setAccount(event.target.value)} />
      </label>
      <label className="check-label"><input type="checkbox" checked={enabled} disabled={busy || !config.ready}
        onChange={(event) => setEnabled(event.target.checked)} /> Refresh every 15 minutes</label>
    </div>
    {!config.ready && <p className="field-hint">Set MYANI_MAL_TOKEN on the server to connect MyAnimeList.</p>}
    {config.lastSync && <p className="card-meta">Last refresh {new Date(config.lastSync).toLocaleString()} · {config.saved} titles retained</p>}
    {config.error && <p className="error" role="alert">{config.error}</p>}
    {error && <p className="error" role="alert">{error}</p>}
    {notice && <p className="notice" role="status">{notice}</p>}
    <div className="episode-actions">
      <button className="secondary" type="submit" disabled={busy || !dirty || !account.trim()}>Save connection</button>
      <button className="secondary" type="button" disabled={busy || dirty || !config.enabled} onClick={() => run(async () => {
        try {
          const { received, running } = await request(`${path}/refresh`, { method: "POST" });
          setNotice(running ? "Still refreshing in the background. Reload this page later." : `Refreshed ${received} titles.`);
        } finally { await onChange(); }
      })}>Refresh now</button>
      <button className="secondary" type="button" disabled={!config.saved} onClick={onView}>View saved copy</button>
    </div>
  </form>;
}

function RemoteLibrary({ provider, request, onImport }) {
  const [page, setPage] = useState(1);
  const [result, setResult] = useState(null);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    request(`/sync/${provider}/items?page=${page}`, { signal: controller.signal }).then((data) => {
      if (!controller.signal.aborted) setResult(data);
    }).catch((error) => { if (!controller.signal.aborted) setError(error.message); });
    return () => controller.abort();
  }, [page, provider, request]);

  return <section className="remote-library" aria-labelledby="remote-library-heading">
    <h2 id="remote-library-heading">{providers[provider]} saved copy</h2>
    {notice && <p className="notice" role="status">{notice}</p>}
    {error && <p className="error" role="alert">{error}</p>}
    {!result && !error && <p role="status">Loading saved titles…</p>}
    {result?.items.length === 0 && <EmptyState title="No saved titles" />}
    {result && <ul className="release-list">{result.items.map((item) => <li key={item.id}>
      <div><strong><a href={item.url} target="_blank" rel="noreferrer">{item.title} ↗</a></strong>
        <p>{[media[item.medium] || item.medium, item.status.replaceAll("_", " "), `${item.progress}${item.total ? ` / ${item.total}` : ""}`, item.score !== null && `${item.score} / 10`].filter(Boolean).join(" · ")}</p></div>
      <button className="secondary" disabled={busy} onClick={async () => {
        setBusy(true); setError(""); setNotice("");
        try {
          const { copied } = await request(`/sync/${provider}/copy`, { method: "POST", body: { id: item.id } });
          if (copied) onImport();
          setNotice(copied ? `Copied ${item.title} to MyAni.` : `${item.title} is already in MyAni.`);
        } catch (error) { setError(error.message); }
        finally { setBusy(false); }
      }}>Copy to MyAni</button>
    </li>)}</ul>}
    {result && (page > 1 || result.hasNext) && <div className="pagination">
      <button className="secondary" disabled={page === 1} onClick={() => { setResult(null); setPage(page - 1); }}>← Previous</button>
      <span>Page {page}</span><button className="secondary" disabled={!result.hasNext} onClick={() => { setResult(null); setPage(page + 1); }}>Next →</button>
    </div>}
  </section>;
}

export default function DataSync({ request, onImport }) {
  const [connections, setConnections] = useState(null);
  const [provider, setProvider] = useState("");
  const [error, setError] = useState("");
  const [backupError, setBackupError] = useState("");
  const [restoring, setRestoring] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    request("/sync", { signal: controller.signal }).then(setConnections)
      .catch((error) => { if (!controller.signal.aborted) setError(error.message); });
    return () => controller.abort();
  }, [request]);

  async function refreshStatus() {
    setConnections(await request("/sync"));
  }

  return <section className="settings" aria-labelledby="data-heading">
    <header className="page-heading"><h1 id="data-heading">Data &amp; sync</h1></header>
    <section className="notification-settings" aria-labelledby="backup-heading">
      <h2 id="backup-heading">MyAni backup</h2>
      <p>Download your watchlist, episode logs, diary, reading library, settings, and saved external libraries as JSON.</p>
      <a className="secondary backup-download" href="/api/backup" download>Download backup</a>
      <form className="triage-toolbar" onSubmit={async (event) => {
        event.preventDefault();
        const file = new FormData(event.currentTarget).get("backup");
        if (!file?.size || file.size > 32 * 1024 * 1024) {
          setBackupError("Choose a MyAni backup file up to 32 MB."); return;
        }
        if (!window.confirm("Restore this backup into this empty library? Its profile sharing will be off after restore.")) return;
        setRestoring(true); setBackupError("");
        try { await request("/backup/restore", { method: "POST", body: file }); window.location.reload(); }
        catch (error) { setBackupError(error.message); setRestoring(false); }
      }}>
        <label>Restore a backup into an empty library<input type="file" name="backup" accept=".json,application/json" required disabled={restoring} /></label>
        <button className="secondary" type="submit" disabled={restoring}>{restoring ? "Restoring…" : "Restore backup"}</button>
      </form>
      {backupError && <p className="error" role="alert">{backupError}</p>}
    </section>
    <section className="notification-settings" aria-labelledby="sync-heading">
      <h2 id="sync-heading">Connected libraries</h2>
      <p>MyAni pulls copies of your remote collections. Each provider stays in control of its own list.</p>
      {error && <p className="error" role="alert">{error}</p>}
      {connections?.map((config) => <Connection key={config.provider} config={config}
        request={request} onChange={refreshStatus} onView={() => setProvider(config.provider)} />)}
    </section>
    {provider && <RemoteLibrary key={provider} provider={provider} request={request} onImport={onImport} />}
  </section>;
}
