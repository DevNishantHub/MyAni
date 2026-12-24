import { useEffect, useState } from "react";
import DiaryEditor from "./DiaryEditor.jsx";
import { categories, media, readingMedia } from "./ratings.js";
import { EmptyState } from "./Views.jsx";
import { searchMinimumMessage, useSearchInput } from "./useSearchInput.js";

const dateLabel = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeZone: "UTC" });
const scoreLabel = new Intl.NumberFormat(undefined, { maximumFractionDigits: 2 });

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

export default function Diary({ entries, preferences, request, animeId }) {
  const [titles, setTitles] = useState(null);
  const [history, setHistory] = useState(null);
  const [medium, setMedium] = useState("");
  const { input, updateInput, q, tooShort, pending } = useSearchInput();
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
    if (tooShort || pending) return;
    const controller = new AbortController();
    const params = new URLSearchParams({ medium, q, page });
    request(`/diary?${params}`, { signal: controller.signal }).then((data) => {
      if (!controller.signal.aborted) setHistory(data);
    }).catch((error) => { if (!controller.signal.aborted) setError(error.message); });
    return () => controller.abort();
  }, [medium, page, pending, q, refresh, request, tooShort]);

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
      <label>Search diary<input type="search" value={input}
        aria-describedby={tooShort ? "diary-search-minimum" : undefined} onChange={(event) => {
          if (!updateInput(event.target.value)) return;
          setPage(1); setHistory(null); setError("");
        }} /></label>
      <label>Medium<select value={medium} onChange={(event) => { setMedium(event.target.value); setPage(1); setHistory(null); setError(""); }}>
        <option value="">All media</option>{Object.entries(media).map(([value, label]) => <option value={value} key={value}>{label}</option>)}
      </select></label>
    </div>
    {error && <p className="error" role="alert">{error} <button className="secondary" onClick={reload}>Retry</button></p>}
    {feedback && <p className="notice" role="status">{feedback}</p>}
    {tooShort ? <p id="diary-search-minimum" role="status">{searchMinimumMessage}</p>
      : !history && !error && <p role="status">{q ? "Searching diary…" : "Loading diary…"}</p>}
    {history?.items.length === 0 && (q ? <EmptyState title="No matching diary entries" />
      : <EmptyState title="No diary entries" detail="Log when you watched or read a title to start its history." />)}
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
