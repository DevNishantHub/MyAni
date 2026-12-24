import { useEffect, useRef, useState } from "react";
import { adaptations, organizerDefaults, priorities } from "./organizer.js";

export const statuses = {
  planned: "Planned", watching: "Watching", completed: "Completed",
  on_hold: "On hold", dropped: "Dropped",
};

export function Brand({ link = false }) {
  const Tag = link ? "a" : "div";
  return <Tag className="brand" href={link ? "#home" : undefined}>
    <img className="brand-icon" src="/myani-logo.png" width="38" height="38" alt="" /> MyAni
  </Tag>;
}

export function SignIn({ error, onSignIn }) {
  const [busy, setBusy] = useState(false);
  const [loginError, setLoginError] = useState("");

  async function submit(event) {
    event.preventDefault();
    const form = event.currentTarget;
    setBusy(true);
    setLoginError("");
    try {
      await onSignIn(Object.fromEntries(new FormData(form)));
    } catch (error) {
      form.elements.password.value = "";
      setLoginError(error.message);
    } finally {
      setBusy(false);
    }
  }

  return <main className="signin">
    <div className="signin-card">
      <Brand />
      <div className="signin-intro"><h1>Sign in</h1><p>Open your MyAni watchlist.</p></div>
      <form className="login-form" onSubmit={submit}>
        <label>Email<input type="email" name="email" autoComplete="username" placeholder="you@example.com" required /></label>
        <label>Password<input type="password" name="password" autoComplete="current-password" placeholder="Your password" required /></label>
        {(loginError || error) && <p className="error" role="alert">{loginError || error}</p>}
        <button className="primary" type="submit" disabled={busy}>Sign in <span aria-hidden="true">→</span></button>
      </form>
    </div>
  </main>;
}

export function EmptyState({ title, detail, children }) {
  return <div className="empty">
    <h3>{title}</h3>
    {detail && <p>{detail}</p>}
    {children}
  </div>;
}

function Poster({ anime }) {
  const [brokenImage, setBrokenImage] = useState("");
  const { image, title } = anime;
  return <div className="cover" aria-hidden="true">
    <span>{title[0]}</span>
    {image && brokenImage !== image && <img src={image} alt="" loading="lazy" onError={() => setBrokenImage(image)} />}
  </div>;
}

export function AnimeCard({ anime, entry, saved, organizer, busy, addDisabled, onAdd, onEdit, onIncrement, onEpisodes, onDiary }) {
  const { id, title, score, type, year, episodes } = anime;
  const titleLink = anime.source || (!anime.custom ? `https://myanimelist.net/anime/${id}` : "");
  const format = { TV: "TV series", Movie: "Film", OVA: "OVA", ONA: "Web series" }[type] || type;
  const metadata = [format, year, episodes && type !== "Movie" ? `${episodes} eps` : ""].filter(Boolean);
  const progressLabel = entry && (episodes ? `${entry.progress} / ${episodes} episodes` : `${entry.progress} episodes watched`);
  return <article className={`anime-card${entry ? " anime-row" : ""}`}>
    <Poster anime={anime} />
    <div className="card-body">
      {!entry && <p className="card-meta">{metadata.join(" · ")}</p>}
      <h3>{titleLink ? <a href={titleLink} target="_blank" rel="noreferrer">{title}</a> : title}</h3>
      {organizer?.adaptation && organizer.adaptation !== "unknown" && <span className="adaptation-label" data-adaptation={organizer.adaptation}>
        {organizer.evidence ? <a href={organizer.evidence} target="_blank" rel="noreferrer">{adaptations[organizer.adaptation]} ↗</a> : adaptations[organizer.adaptation]}
      </span>}
      {entry ? <p className="card-meta">{metadata.join(" · ")}</p> :
        <span className="score" role="img" aria-label={score ? `MyAnimeList score ${score} out of 10` : "No rating"}>{score ? `★ ${score.toFixed(2)}` : "Unrated"}</span>}
      {entry?.status === "planned" && organizer && <>
        <p className="card-meta triage-meta">{[organizer.pinned && "Up Next", organizer.priority !== "normal" && `${priorities[organizer.priority]} priority`, ...organizer.moods].filter(Boolean).join(" · ")}</p>
        {organizer.planNote && <p className="card-meta plan-note">{organizer.planNote}</p>}
      </>}
    </div>
    {entry && <div className="row-progress">
        <span className="state" data-status={entry.status}>{statuses[entry.status]}</span>
        <span className="progress-label">{progressLabel}</span>
        {entry.skipped > 0 && <span className="progress-label">{entry.skipped} skipped</span>}
        {episodes > 0 && <progress max={episodes} value={entry.progress} aria-label={progressLabel} />}
    </div>}
      <div className="card-action">
        {entry ? <>
          <button className="secondary" disabled={busy} aria-label={`Edit ${title}`} onClick={() => onEdit(entry)}>Edit</button>
          <button className="secondary" disabled={busy} aria-label={`Episodes for ${title}`} onClick={() => onEpisodes(entry)}>Episodes</button>
          <button className="secondary" disabled={busy} aria-label={`Log diary entry for ${title}`} onClick={() => onDiary(entry)}>Log watch</button>
          <button className="secondary" aria-label={`Log one episode of ${title}`}
            disabled={busy || entry.status === "completed" || (episodes > 0 && entry.progress >= episodes)}
            onClick={() => onIncrement(entry)}>+1 episode</button>
        </> : <button className={`secondary${saved ? " saved" : ""}`} disabled={addDisabled || saved || busy}
          aria-label={saved ? `${title} is in your watchlist` : `Add ${title} to watchlist`} onClick={() => onAdd(anime)}>
          {saved ? "✓ Saved" : busy ? "Adding…" : "+ Watchlist"}
        </button>}
      </div>
  </article>;
}

export function EditDialog({ entry, busy, error, request, onClose, onSave, onRemove }) {
  const dialog = useRef(null);
  const [status, setStatus] = useState(entry.status);
  const [progress, setProgress] = useState(entry.progress);
  const [organizer, setOrganizer] = useState(() => ({ ...organizerDefaults, ...entry.organizer }));
  const [moods, setMoods] = useState(() => (entry.organizer?.moods || []).join(", "));
  const [sources, setSources] = useState(null);
  const [sourceError, setSourceError] = useState("");
  const [loadingSources, setLoadingSources] = useState(false);
  const total = entry.anime.episodes;
  const completed = status === "completed" && total > 0;

  function change(key, value) {
    setOrganizer((current) => ({ ...current, [key]: value }));
  }

  async function lookupSources() {
    setSourceError("");
    setLoadingSources(true);
    try {
      setSources(await request(`/anime/${entry.anime.id}/sources`));
    } catch (error) {
      setSourceError(error.message);
    } finally {
      setLoadingSources(false);
    }
  }

  useEffect(() => {
    const node = dialog.current;
    node.showModal();
    return () => node.close();
  }, []);

  return <dialog className="watchlist-edit" ref={dialog} aria-labelledby="edit-title" onCancel={(event) => {
    event.preventDefault();
    if (!busy) onClose();
  }}>
    <form id="edit-form" onSubmit={(event) => {
      event.preventDefault();
      onSave(status, entry.tracking ? undefined : completed ? total : Number(progress), {
        ...organizer, moods: moods.split(",").map((mood) => mood.trim()).filter(Boolean),
      });
    }}>
      <div className="dialog-header">
        <h2 id="edit-title">{entry.anime.title}</h2>
        <button className="icon-button" type="button" aria-label="Close" disabled={busy} onClick={onClose}>×</button>
      </div>
      <div className="form-field">
        <label htmlFor="edit-status">Watch status</label>
        <select id="edit-status" required value={status} disabled={busy} onChange={(event) => setStatus(event.target.value)}>
          {Object.entries(statuses).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
        </select>
      </div>
      {!entry.tracking && <label>Episodes watched<input type="number" min="0" max={total || 1000000} step="1" required
        disabled={busy} readOnly={completed} value={completed ? total : progress} onChange={(event) => setProgress(event.target.value)} /></label>}
      <details className="entry-details" open={entry.status === "planned" ? true : undefined}>
        <summary>Planning and priority</summary>
        <div className="entry-fields">
          <label>Priority<select disabled={busy} value={organizer.priority} onChange={(event) => change("priority", event.target.value)}>
            {Object.entries(priorities).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
          </select></label>
          <label className="check-label"><input type="checkbox" checked={organizer.pinned} disabled={busy}
            onChange={(event) => change("pinned", event.target.checked)} /> Pin to Up Next</label>
          <label>Why did I add this?<textarea rows="2" maxLength={1000} disabled={busy} value={organizer.planNote}
            onChange={(event) => change("planNote", event.target.value)} /></label>
          <label>Moods<input value={moods} disabled={busy} onChange={(event) => setMoods(event.target.value)}
            placeholder="Light episodic comedy, heavy thriller" /><span className="field-hint">Separate up to eight moods with commas.</span></label>
        </div>
      </details>
      <details className="entry-details">
        <summary>Adaptation coverage</summary>
        <div className="entry-fields">
          <label>Your adaptation label<select disabled={busy} value={organizer.adaptation} onChange={(event) => change("adaptation", event.target.value)}>
            {Object.entries(adaptations).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
          </select></label>
          <label>Reference link<input type="url" maxLength={1000} disabled={busy} value={organizer.evidence}
            onChange={(event) => change("evidence", event.target.value)} placeholder="https://…" /></label>
          {!entry.anime.custom && <button type="button" className="secondary" disabled={busy || loadingSources} onClick={lookupSources}>{loadingSources ? "Checking…" : "Find source material"}</button>}
          {sourceError && <p className="error" role="alert">{sourceError}</p>}
          {sources?.length === 0 && <p>No manga or novel source is listed for this title.</p>}
          {sources?.length > 0 && <ul className="source-links">{sources.map((source) => <li key={source.id}>
            <a href={`https://myanimelist.net/manga/${source.id}`} target="_blank" rel="noreferrer">{source.name} ↗</a>
          </li>)}</ul>}
        </div>
      </details>
      {error && <p className="error" role="alert">{error}</p>}
      <div className="dialog-actions">
        <button className="danger" type="button" disabled={busy} onClick={() => {
          if (window.confirm(`Remove ${entry.anime.title} from your watchlist?`)) onRemove();
        }}>Remove</button>
        <button className="primary" type="submit" disabled={busy}>Save changes</button>
      </div>
    </form>
  </dialog>;
}
