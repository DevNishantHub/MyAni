import { useEffect, useRef, useState } from "react";
import { categories, equalRubric, media, mediaScale, readingMedia, scales } from "./ratings.js";
import { EmptyState } from "./Views.jsx";

const localDate = new Intl.DateTimeFormat("en-CA", { year: "numeric", month: "2-digit", day: "2-digit" });
const dateLabel = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeZone: "UTC" });
const scoreLabel = new Intl.NumberFormat(undefined, { maximumFractionDigits: 2 });

function today() {
  const parts = Object.fromEntries(localDate.formatToParts(new Date()).map(({ type, value }) => [type, value]));
  return `${parts.year}-${parts.month}-${parts.day}`;
}

function Score({ entry }) {
  if (entry.rating.mode === "bookmark") return <span>Unrated</span>;
  const value = entry.rating.mode === "stars" ? `${entry.rating.value}★ / 5` : `${scoreLabel.format(entry.score)} / 10`;
  const difference = entry.previous === null ? null : Math.round((entry.score - entry.previous) * 100) / 100;
  return <span className="diary-score">
    <strong>{value}</strong>
    {entry.rating.rubric && <span>{entry.rating.rubric.name}</span>}
    {difference !== null && <span className="score-change">{difference === 0 ? "No score change" :
      `${difference > 0 ? "+" : "−"}${scoreLabel.format(Math.abs(difference))} / 10 vs previous rating`}</span>}
  </span>;
}

function DiaryEditor({ edit, selectionDefault, titles, entries, preferences, request, onClose, onSaved }) {
  const dialog = useRef(null);
  const [selection, setSelection] = useState(selectionDefault || "");
  const titleById = new Map(titles.map((title) => [title.id, title]));
  const savedAnime = (entries || []).filter((item) => !titles.some((title) => title.animeId === item.anime.id));
  const [kind, id] = selection.split(":");
  const medium = edit?.title.medium || (kind === "title" ? titleById.get(Number(id))?.medium : kind === "anime" ? "anime" : kind === "new" ? id : null);
  const defaultMode = preferences[mediaScale[medium]] || "bookmark";
  const [mode, setMode] = useState(edit?.rating.mode || defaultMode);
  const [date, setDate] = useState(edit?.date || today);
  const [notes, setNotes] = useState(edit?.notes || "");
  const [value, setValue] = useState(edit?.rating.value ?? "");
  const [newTitle, setNewTitle] = useState("");
  const [preset, setPreset] = useState(edit?.rating.rubric ? "snapshot" : "equal");
  const [scores, setScores] = useState(edit?.rating.scores || categories.map(() => ""));
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const rubric = preset === "snapshot" ? edit.rating.rubric : preset === "equal" ? equalRubric : preferences.rubrics[Number(preset)];
  const ready = rubric.weights.every((weight, index) => !weight || scores[index] !== "");
  const weightSum = rubric.weights.reduce((sum, weight) => sum + weight, 0);
  const scorePreview = ready && weightSum ? rubric.weights.reduce((sum, weight, index) => sum + Number(scores[index]) * weight, 0) / weightSum : null;

  useEffect(() => {
    const node = dialog.current;
    node.showModal();
    return () => node.close();
  }, []);

  function choose(event) {
    const value = event.target.value;
    const [kind, id] = value.split(":");
    const nextMedium = kind === "title" ? titleById.get(Number(id))?.medium : kind === "anime" ? "anime" : id;
    setMode(preferences[mediaScale[nextMedium]] || "bookmark");
    setValue("");
    setSelection(value);
  }

  async function submit(event) {
    event.preventDefault();
    setError("");
    setBusy(true);
    try {
      const rating = mode === "weighted" ? { mode, rubric, scores: scores.map(Number) } :
        mode === "bookmark" ? { mode } : { mode, value: Number(value) };
      const body = { date, notes, rating };
      if (!edit) {
        if (kind === "new") {
          const title = await request("/diary/titles", { method: "POST", body: { medium, title: newTitle } });
          body.titleId = title.id;
        } else if (kind === "anime") body.animeId = Number(id);
        else body.titleId = Number(id);
      }
      await request(edit ? `/diary/${edit.id}` : "/diary", { method: edit ? "PUT" : "POST", body });
      onSaved(edit ? "Diary entry updated." : "Diary entry added.");
    } catch (error) {
      setError(error.message);
    } finally {
      setBusy(false);
    }
  }

  return <dialog className="diary-editor" ref={dialog} aria-labelledby="diary-editor-heading" onCancel={(event) => {
    event.preventDefault(); if (!busy) onClose();
  }}>
    <form className="entry-fields" onSubmit={submit}>
      <div className="dialog-header"><h2 id="diary-editor-heading">{edit ? "Edit diary entry" : "Log a diary entry"}</h2>
        <button className="icon-button" type="button" aria-label="Close" disabled={busy} onClick={onClose}>×</button></div>
      {edit ? <p><strong>{edit.title.title}</strong></p> : <label className="setting-field">Title
        <select value={selection} onChange={choose} required disabled={busy}>
          <option value="" disabled>Choose a title</option>
          <optgroup label="Diary titles">{titles.map((title) => <option key={title.id} value={`title:${title.id}`}>{title.title} · {media[title.medium]}</option>)}</optgroup>
          <optgroup label="Watchlist">{savedAnime.map(({ anime }) => <option key={anime.id} value={`anime:${anime.id}`}>{anime.title}</option>)}</optgroup>
          <optgroup label="New reading title">{Object.entries(readingMedia).map(([value, label]) => <option key={value} value={`new:${value}`}>Add {label}</option>)}</optgroup>
        </select>
      </label>}
      {!edit && kind === "new" && <label className="setting-field">Reading title<input required maxLength={300} value={newTitle}
        disabled={busy} onChange={(event) => setNewTitle(event.target.value)} /></label>}
      <div className="settings-fields">
        <label className="setting-field">Date<input type="date" min="1900-01-01" max={today()} value={date} required disabled={busy} onChange={(event) => setDate(event.target.value)} /></label>
        <label className="setting-field">Rating style<select value={mode} disabled={busy || !medium} onChange={(event) => { setMode(event.target.value); setValue(""); }}>
          {Object.entries(scales).map(([value, label]) => <option value={value} key={value}>{label}</option>)}
          {medium === "anime" && <option value="weighted">Weighted rubric</option>}
        </select></label>
      </div>
      {(mode === "decimal" || mode === "stars") && <label className="setting-field">{mode === "decimal" ? "Score out of 10" : "Stars out of 5"}
        <input type="number" required min="0" max={mode === "decimal" ? 10 : 5} step={mode === "decimal" ? 0.1 : 0.5}
          value={value} disabled={busy} onChange={(event) => setValue(event.target.value)} />
      </label>}
      {mode === "weighted" && <>
        <label className="setting-field">Rubric preset<select value={preset} disabled={busy} onChange={(event) => setPreset(event.target.value)}>
          {edit?.rating.rubric && <option value="snapshot">{edit.rating.rubric.name} (original weights)</option>}
          <option value="equal">{equalRubric.name}</option>
          {preferences.rubrics.map((item, index) => <option key={item.name} value={index}>{item.name}</option>)}
        </select></label>
        <div className="rubric-fields">{categories.map((category, index) => <label className="setting-field" key={category}>
          {category} <span className="field-hint">Weight {rubric.weights[index]}</span>
          <input aria-label={`${category} score`} type="number" min="0" max="10" step="0.1" required={rubric.weights[index] > 0}
            value={scores[index]} disabled={busy || rubric.weights[index] === 0}
            onChange={(event) => setScores((current) => current.map((score, i) => i === index ? event.target.value : score))} />
        </label>)}</div>
        {scorePreview !== null && <p role="status">Weighted score <strong>{scoreLabel.format(scorePreview)} / 10</strong></p>}
      </>}
      <label className="setting-field">Notes<textarea rows="4" maxLength={2000} disabled={busy} value={notes} onChange={(event) => setNotes(event.target.value)} /></label>
      {error && <p className="error" role="alert">{error}</p>}
      <div className="dialog-actions"><button className="primary" type="submit" disabled={busy}>{busy ? "Saving…" : "Save entry"}</button></div>
    </form>
  </dialog>;
}

export default function Diary({ entries, preferences, request, animeId }) {
  const [titles, setTitles] = useState(null);
  const [history, setHistory] = useState(null);
  const [medium, setMedium] = useState("");
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(1);
  const [refresh, setRefresh] = useState(0);
  const [editor, setEditor] = useState(null);
  const [error, setError] = useState("");
  const [feedback, setFeedback] = useState("");
  const [deleting, setDeleting] = useState(0);
  const [bookmarkBusy, setBookmarkBusy] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    request("/diary/titles", { signal: controller.signal }).then((data) => {
      if (!controller.signal.aborted) setTitles(data);
    }).catch((error) => { if (!controller.signal.aborted) setError(error.message); });
    return () => controller.abort();
  }, [refresh, request]);

  useEffect(() => {
    const controller = new AbortController();
    const params = new URLSearchParams({ medium, q: query.trim(), page });
    request(`/diary?${params}`, { signal: controller.signal }).then((data) => {
      if (!controller.signal.aborted) setHistory(data);
    }).catch((error) => { if (!controller.signal.aborted) setError(error.message); });
    return () => controller.abort();
  }, [medium, page, query, refresh, request]);

  function close() {
    setEditor(null);
    if (animeId) window.location.hash = "#diary";
  }

  function reload() {
    setHistory(null);
    setError("");
    setRefresh((value) => value + 1);
  }

  async function remove(entry) {
    if (!window.confirm(`Remove the ${entry.date} diary entry for ${entry.title.title}?`)) return;
    setDeleting(entry.id);
    setError("");
    try {
      await request(`/diary/${entry.id}`, { method: "DELETE" });
      if (history.items.length === 1 && page > 1) setPage(page - 1);
      reload();
      setFeedback("Diary entry removed.");
    } catch (error) {
      setError(error.message);
    } finally {
      setDeleting(0);
    }
  }

  async function bookmark(event) {
    event.preventDefault();
    const form = event.currentTarget;
    setError("");
    setBookmarkBusy(true);
    try {
      const body = Object.fromEntries(new FormData(form));
      await request("/diary/titles", { method: "POST", body });
      form.reset();
      setRefresh((value) => value + 1);
      setFeedback("Reading bookmark saved.");
    } catch (error) {
      setError(error.message);
    } finally {
      setBookmarkBusy(false);
    }
  }

  async function unbookmark(title) {
    setError("");
    setBookmarkBusy(true);
    try {
      await request(`/diary/titles/${title.id}/bookmark`, { method: "DELETE" });
      setTitles((items) => items.map((item) => item.id === title.id ? { ...item, bookmarked: false } : item));
    } catch (error) {
      setError(error.message);
    } finally {
      setBookmarkBusy(false);
    }
  }

  const currentTitle = animeId && titles?.find((title) => title.animeId === animeId);
  const entryReady = animeId && titles && entries?.some(({ anime }) => anime.id === animeId);
  const selection = currentTitle ? `title:${currentTitle.id}` : entryReady ? `anime:${animeId}` : "";

  return <section aria-labelledby="diary-heading" className="diary">
    <header className="page-heading"><h1 id="diary-heading">Diary</h1><button className="primary" disabled={!titles} onClick={() => setEditor({})}>Log entry</button></header>
    <div className="triage-toolbar">
      <label>Search diary<input type="search" value={query} onChange={(event) => { setQuery(event.target.value); setPage(1); setHistory(null); setError(""); }} /></label>
      <label>Medium<select value={medium} onChange={(event) => { setMedium(event.target.value); setPage(1); setHistory(null); setError(""); }}>
        <option value="">All media</option>{Object.entries(media).map(([value, label]) => <option value={value} key={value}>{label}</option>)}
      </select></label>
    </div>
    {error && <p className="error" role="alert">{error} <button className="secondary" onClick={reload}>Retry</button></p>}
    {feedback && <p className="notice" role="status">{feedback}</p>}
    {!history && !error && <p role="status">Loading diary…</p>}
    {history?.items.length === 0 && <EmptyState title="No diary entries" detail="Log when you watched or read a title to start its history." />}
    {history?.items.length > 0 && <ol className="diary-list">{history.items.map((entry) => <li key={entry.id}>
      <time dateTime={entry.date}>{dateLabel.format(new Date(`${entry.date}T00:00:00Z`))}</time>
      <div className="diary-entry">
        <h2>{entry.title.title}</h2>
        <p className="card-meta">{media[entry.title.medium]} · {entry.title.medium === "anime" ? entry.number === 1 ? "Watch" : "Rewatch" : entry.number === 1 ? "Read" : "Reread"} #{entry.number}</p>
        <Score entry={entry} />
        {entry.rating.rubric && <details>
          <summary>Category scores and weights</summary>
          <dl className="diary-categories">{categories.map((category, index) => <div key={category}><dt>{category}</dt>
            <dd>{entry.rating.scores[index]} / 10 · weight {entry.rating.rubric.weights[index]}</dd></div>)}</dl>
        </details>}
        {entry.notes && <p className="diary-notes">{entry.notes}</p>}
      </div>
      <div className="episode-actions">
        <button className="secondary" onClick={() => setEditor({ entry })} aria-label={`Edit diary entry for ${entry.title.title} on ${entry.date}`}>Edit</button>
        <button className="secondary" disabled={deleting !== 0} onClick={() => remove(entry)} aria-label={`Remove diary entry for ${entry.title.title} on ${entry.date}`}>Remove</button>
      </div>
    </li>)}</ol>}
    {history && (page > 1 || history.hasNext) && <div className="pagination">
      <button className="secondary" disabled={page === 1} onClick={() => { setHistory(null); setPage(page - 1); }}>← Previous</button>
      <span>Page {page}</span><button className="secondary" disabled={!history.hasNext || page >= 10000}
        onClick={() => { setHistory(null); setPage(page + 1); }}>Next →</button>
    </div>}
    <details className="reading-bookmarks">
      <summary>Reading bookmarks</summary>
      <form className="triage-toolbar" onSubmit={bookmark}>
        <label>Reading title<input name="title" maxLength={300} required /></label>
        <label>Reading medium<select name="medium">{Object.entries(readingMedia).map(([value, label]) => <option key={value} value={value}>{label}</option>)}</select></label>
        <button className="secondary" disabled={bookmarkBusy} type="submit">Add bookmark</button>
      </form>
      <ul className="release-list">{titles?.filter((title) => title.bookmarked).map((title) => <li key={title.id}>
        <span><strong>{title.title}</strong> · {media[title.medium]}</span>
        <div className="episode-actions">
          <button className="secondary" onClick={() => setEditor({ selection: `title:${title.id}` })}>Log read</button>
          <button className="secondary" disabled={bookmarkBusy} onClick={() => unbookmark(title)}>Remove bookmark</button>
        </div>
      </li>)}</ul>
    </details>
    {titles && (editor || selection) && <DiaryEditor edit={editor?.entry} selectionDefault={editor?.selection || selection} titles={titles} entries={entries}
      request={request} preferences={preferences} onClose={close} onSaved={(message) => { close(); setFeedback(message); setPage(1); reload(); }} />}
  </section>;
}
