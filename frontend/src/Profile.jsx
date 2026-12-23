import { useEffect, useState } from "react";
import { api } from "./api.js";
import { Brand, EmptyState, statuses } from "./Views.jsx";
import { media } from "./ratings.js";

function ProfileBlock({ block }) {
  if (!block.items.length) return <p className="card-meta">No entries to show.</p>;
  if (block.kind === "watchlist") {
    return <div className="profile-statuses">{Object.entries(statuses).map(([status, label]) => {
      const entries = block.items.filter((item) => item.status === status);
      return entries.length > 0 && <section key={status}>
        <h3>{label}</h3>
        <ul>{entries.map((item, index) => <li key={index}><span>{item.title}</span>
          {item.progress !== undefined && <span className="card-meta">{item.progress} watched</span>}
        </li>)}</ul>
      </section>;
    })}</div>;
  }
  if (block.kind === "activity") {
    const max = Math.max(...block.items.map((item) => item.count));
    return <ul className="profile-activity">{block.items.map((item) => <li key={item.date}>
      <time dateTime={item.date}>{item.date}</time>
      <progress aria-label={`${item.count} entries on ${item.date}`} value={item.count} max={max} />
      <span>{item.count}</span>
    </li>)}</ul>;
  }
  return <ul>{block.items.map((item, index) => <li key={index}>
    <span>{item.title}</span><span className="card-meta">{[
      media[item.medium], item.date, item.score !== undefined && `${item.score} / 10`, item.progress !== undefined && `${item.progress} chapters`,
    ].filter(Boolean).join(" · ")}</span>
  </li>)}</ul>;
}

function ProfileDisplay({ profile }) {
  return <div className="profile-display">
    <h1>{profile.name}</h1>
    {profile.bio && <p className="profile-bio">{profile.bio}</p>}
    <div className={`profile-sections profile-${profile.layout}`}>{profile.blocks.map((block) => <section key={block.kind}>
      <h2>{block.title}</h2><ProfileBlock block={block} />
    </section>)}</div>
  </div>;
}

export function SharedProfile({ shareKey }) {
  const [profile, setProfile] = useState(null);
  const [error, setError] = useState("");
  useEffect(() => {
    const controller = new AbortController();
    api(`/shared/${encodeURIComponent(shareKey)}`, { signal: controller.signal }).then(setProfile)
      .catch((error) => { if (!controller.signal.aborted) setError(error.message); });
    return () => controller.abort();
  }, [shareKey]);
  return <div className="app"><header className="site-header"><div className="site-header-inner"><Brand link /></div></header>
    <main className="workspace">{error ? <EmptyState title="Profile unavailable" detail={error} /> : profile ?
      <ProfileDisplay profile={profile} /> : <p role="status">Loading profile…</p>}</main>
  </div>;
}

export default function Profile({ request }) {
  const [config, setConfig] = useState(null);
  const [draft, setDraft] = useState(null);
  const [preview, setPreview] = useState(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [retry, setRetry] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    Promise.all([request("/profile", { signal: controller.signal }), request("/profile/preview", { signal: controller.signal })])
      .then(([config, preview]) => {
        if (controller.signal.aborted) return;
        setConfig(config); setDraft(config.settings); setPreview(preview);
      }).catch((error) => { if (!controller.signal.aborted) setError(error.message); });
    return () => controller.abort();
  }, [request, retry]);

  function change(key, value) {
    setDraft((settings) => ({ ...settings, [key]: value }));
    setError(""); setNotice("");
  }

  function editBlock(index, key, value) {
    change("blocks", draft.blocks.map((block, i) => i === index ? { ...block, [key]: value } : block));
  }

  function move(index, step) {
    const blocks = [...draft.blocks];
    [blocks[index], blocks[index + step]] = [blocks[index + step], blocks[index]];
    change("blocks", blocks);
  }

  async function save(event, rotate = false) {
    event?.preventDefault();
    setBusy(true); setError(""); setNotice("");
    try {
      const saved = await request("/profile", { method: "PUT", body: { settings: rotate ? config.settings : draft, rotate } });
      setConfig(saved);
      if (!rotate) {
        setDraft(saved.settings);
        setPreview(await request("/profile/preview"));
      }
      setNotice(rotate ? "New profile link created. The previous link is revoked." : "Profile saved.");
    } catch (error) { setError(error.message); }
    finally { setBusy(false); }
  }

  async function showDraft() {
    setBusy(true); setError(""); setNotice("");
    try { setPreview(await request("/profile/preview", { method: "POST", body: draft })); }
    catch (error) { setError(error.message); }
    finally { setBusy(false); }
  }

  if (!draft) return <section><h1>Profile builder</h1>{error ? <p className="error" role="alert">{error} <button className="secondary" onClick={() => { setError(""); setRetry((value) => value + 1); }}>Retry</button></p> : <p role="status">Loading profile…</p>}</section>;
  const link = config.key ? `${window.location.origin}/#share/${config.key}` : "";
  return <section aria-labelledby="builder-heading">
    <header className="page-heading"><h1 id="builder-heading">Profile builder</h1></header>
    <div className="profile-builder">
      <form className="settings-form" onSubmit={save}>
        <fieldset disabled={busy}>
          <legend>Sharing</legend>
          <div className="entry-fields">
            <label className="check-label"><input type="checkbox" checked={draft.enabled} onChange={(event) => change("enabled", event.target.checked)} /> Share with an unlisted link</label>
            <p className="field-hint">Anyone with the link can view the sections you publish.</p>
            {link && <label className="setting-field">Profile link<input type="url" readOnly value={link} onFocus={(event) => event.target.select()} /></label>}
            {link && <div className="episode-actions"><button className="secondary" type="button" onClick={async () => {
              try { await navigator.clipboard.writeText(link); setNotice("Profile link copied."); }
              catch { setError("Select the link above to copy it."); }
            }}>Copy link</button>
              <a className="secondary" href={link} target="_blank" rel="noreferrer">Open link</a>
              <button className="secondary" type="button" disabled={!draft.enabled || busy} onClick={() => save(null, true)}>Replace link</button>
            </div>}
          </div>
        </fieldset>
        <fieldset disabled={busy}>
          <legend>Layout</legend>
          <div className="entry-fields">
            <label className="setting-field">Bio<textarea rows="3" maxLength={500} value={draft.bio} onChange={(event) => change("bio", event.target.value)} /></label>
            <label className="setting-field">Arrangement<select value={draft.layout} onChange={(event) => change("layout", event.target.value)}>
              <option value="stack">One column</option><option value="grid">Two columns</option>
            </select></label>
            {draft.blocks.map((block, index) => <div className="profile-block-builder" key={block.kind}>
              <label className="check-label"><input type="checkbox" checked={block.visible} onChange={(event) => editBlock(index, "visible", event.target.checked)} /> Show {block.kind}</label>
              <input aria-label={`${block.kind} heading`} maxLength={50} value={block.title} required onChange={(event) => editBlock(index, "title", event.target.value)} />
              <div className="episode-actions"><button type="button" className="icon-button" aria-label={`Move ${block.kind} up`} disabled={index === 0} onClick={() => move(index, -1)}>↑</button>
                <button type="button" className="icon-button" aria-label={`Move ${block.kind} down`} disabled={index === draft.blocks.length - 1} onClick={() => move(index, 1)}>↓</button></div>
            </div>)}
          </div>
        </fieldset>
        <fieldset disabled={busy}>
          <legend>Visible details</legend>
          <div className="settings-fields">
            {Object.entries(statuses).map(([status, name]) => <label key={status} className="check-label">
              <input type="checkbox" checked={draft.statuses.includes(status)} onChange={(event) => change("statuses", event.target.checked ?
                [...draft.statuses, status] : draft.statuses.filter((value) => value !== status))} /> Show {name}
            </label>)}
            {Object.entries({ showProgress: "Show progress counts", showRatings: "Show diary ratings", showDates: "Show dates and allow activity" })
              .map(([key, label]) => <label key={key} className="check-label"><input type="checkbox" checked={draft[key]}
                onChange={(event) => change(key, event.target.checked)} /> {label}</label>)}
          </div>
        </fieldset>
        {error && <p className="error" role="alert">{error}</p>}
        {notice && <p className="notice" role="status">{notice}</p>}
        <div className="episode-actions"><button className="primary" type="submit" disabled={busy}>Save profile</button>
          <button className="secondary" type="button" disabled={busy} onClick={showDraft}>Preview draft</button></div>
      </form>
      <div className="profile-preview"><p className="card-meta">Profile preview</p>{preview && <ProfileDisplay profile={preview} />}</div>
    </div>
  </section>;
}
