import { useEffect, useState } from "react";
import { readingMedia } from "./ratings.js";
import { EmptyState } from "./Views.jsx";
import { searchMinimumMessage, useSearchInput } from "./useSearchInput.js";

const formats = { "": "All catalog formats", manga: "Manga", manhwa: "Manhwa", manhua: "Manhua", lightnovel: "Light novel", novel: "Novel" };
const states = { planned: "Planned", reading: "Reading", completed: "Completed", on_hold: "On hold", dropped: "Dropped" };

function ShelfEntry({ item, request, onChange }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function run(work) {
    setBusy(true); setError("");
    try { await work(); }
    catch (error) { setError(error.message); }
    finally { setBusy(false); }
  }

  return <article className="reading-entry">
    {item.cover && <img src={item.cover} alt="" loading="lazy" />}
    <div>
      <h3>{item.source ? <a href={item.source} target="_blank" rel="noreferrer">{item.title} ↗</a> : item.title}</h3>
      <p className="card-meta">{readingMedia[item.medium]} · {states[item.status]} · {item.chapters}{item.totalChapters ? ` / ${item.totalChapters}` : ""} chapters</p>
      <details className="entry-details">
        <summary>Edit reading progress</summary>
        <form className="entry-fields" onSubmit={(event) => {
          event.preventDefault();
          const form = new FormData(event.currentTarget);
          run(async () => {
            await request(`/reading/${item.id}`, { method: "PUT", body: {
              chapters: Number(form.get("chapters")), totalChapters: Number(form.get("total")),
              status: form.get("status"), source: form.get("source"),
            } });
            await onChange("Reading progress saved.");
          });
        }}>
          <div className="settings-fields">
            <label className="setting-field">Status<select name="status" defaultValue={item.status}>
              {Object.entries(states).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
            </select></label>
            <label className="setting-field">Chapters read<input type="number" name="chapters" min="0" max="1000000" defaultValue={item.chapters} required /></label>
            <label className="setting-field">Total chapters<input type="number" name="total" min="0" max="1000000" defaultValue={item.totalChapters || ""} /></label>
            <label className="setting-field">Source link<input type="url" name="source" defaultValue={item.source} /></label>
          </div>
          <div className="episode-actions"><button className="primary" disabled={busy}>Save progress</button>
            <button className="secondary" type="button" disabled={busy} onClick={() => run(async () => {
              await request(`/diary/titles/${item.id}/bookmark`, { method: "DELETE" });
              await onChange("Removed from the reading shelf.");
            })}>Remove bookmark</button></div>
          {error && <p className="error" role="alert">{error}</p>}
        </form>
      </details>
    </div>
  </article>;
}

export default function Reading({ request }) {
  const [tab, setTab] = useState("catalog");
  const [shelf, setShelf] = useState(null);
  const [catalog, setCatalog] = useState(null);
  const { input, updateInput, q, tooShort, pending, submit } = useSearchInput();
  const [query, setQuery] = useState({ type: "", page: 1 });
  const [shelfFilter, setShelfFilter] = useState("");
  const [error, setError] = useState("");
  const [catalogError, setCatalogError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    request("/diary/titles", { signal: controller.signal }).then((items) => {
      if (!controller.signal.aborted) setShelf(items.filter((item) => item.bookmarked));
    }).catch((error) => { if (!controller.signal.aborted) setError(error.message); });
    return () => controller.abort();
  }, [request]);

  useEffect(() => {
    if (tab !== "catalog" || tooShort || pending) return;
    const controller = new AbortController();
    request(`/reading/catalog?${new URLSearchParams({ ...query, q })}`, { signal: controller.signal }).then((data) => {
      if (!controller.signal.aborted) {
        setCatalog(data);
        setCatalogError("");
      }
    }).catch((error) => { if (!controller.signal.aborted) setCatalogError(error.message); });
    return () => controller.abort();
  }, [pending, q, query, request, tab, tooShort]);

  async function reload(message) {
    const items = await request("/diary/titles");
    setShelf(items.filter((item) => item.bookmarked));
    setNotice(message);
  }

  async function add(path, body) {
    setBusy(true); setError("");
    try {
      const saved = await request(path, { method: "POST", body });
      await reload(`Bookmarked ${saved.title}.`);
      return true;
    } catch (error) {
      setError(error.message);
      return false;
    } finally { setBusy(false); }
  }

  function search(next) {
    setCatalogError(""); setCatalog(null); setQuery(next);
  }

  return <section aria-labelledby="reading-heading">
    <header className="page-heading"><h1 id="reading-heading">Manga</h1><a className="secondary" href="#diary">Reading diary</a></header>
    <div className="filters" role="group" aria-label="Manga views">
      <button type="button" aria-pressed={tab === "catalog"} onClick={() => { setError(""); setTab("catalog"); }}>Browse catalog</button>
      <button type="button" aria-pressed={tab === "shelf"} onClick={() => { setError(""); setTab("shelf"); }}>My shelf</button>
    </div>
    {error && <p className="error" role="alert">{error}</p>}
    {notice && <p className="notice" role="status">{notice}</p>}
    {tab === "shelf" ? <>
      <details className="reading-bookmarks"><summary>Add a title by hand</summary>
        <form className="triage-toolbar" onSubmit={async (event) => {
          event.preventDefault();
          const form = event.currentTarget;
          if (await add("/diary/titles", Object.fromEntries(new FormData(form)))) form.reset();
        }}>
          <label>Reading title<input name="title" maxLength={300} required /></label>
          <label>Medium<select name="medium">{Object.entries(readingMedia).map(([value, title]) => <option key={value} value={value}>{title}</option>)}</select></label>
          <label>Source link<input type="url" name="source" maxLength={1000} placeholder="https://…" /></label>
          <button type="submit" className="primary" disabled={busy}>Bookmark title</button>
        </form>
      </details>
      <div className="triage-toolbar"><label>Show medium<select value={shelfFilter} onChange={(event) => setShelfFilter(event.target.value)}>
        <option value="">All reading</option>{Object.entries(readingMedia).map(([value, title]) => <option key={value} value={value}>{title}</option>)}
      </select></label></div>
      {shelf?.filter((item) => !shelfFilter || item.medium === shelfFilter).map((item) => <ShelfEntry key={item.id} item={item} request={request} onChange={reload} />)}
      {shelf && !shelf.some((item) => !shelfFilter || item.medium === shelfFilter) && <EmptyState title="No bookmarks here" detail="Browse the catalog or add a title by hand." />}
    </> : <>
      <form className="triage-toolbar" role="search" onSubmit={(event) => {
        event.preventDefault();
        if (tooShort) return;
        submit();
        search({ ...query, page: 1 });
      }}>
        <label>Search reading catalog<input type="search" maxLength={300} value={input}
          aria-describedby={tooShort ? "reading-search-minimum" : undefined}
          onChange={(event) => { if (updateInput(event.target.value)) search({ ...query, page: 1 }); }} /></label>
        <label>Catalog format<select value={query.type} onChange={(event) => search({ ...query, type: event.target.value, page: 1 })}>
          {Object.entries(formats).map(([value, title]) => <option key={value} value={value}>{title}</option>)}
        </select></label>
        <button type="submit" className="primary" disabled={tooShort}>Search</button>
      </form>
      {tooShort ? <p id="reading-search-minimum" role="status">{searchMinimumMessage}</p>
        : catalogError ? <p className="error" role="alert">{catalogError} <button className="secondary" onClick={() => search({ ...query })}>Retry catalog</button></p>
        : !catalog && <p role="status">{q ? "Searching catalog…" : "Loading catalog…"}</p>}
      {catalog?.items.length === 0 && <EmptyState title="No matching reading titles" />}
      {catalog && <div className="grid">{catalog.items.map((item) => <article className="anime-card" key={item.id}>
        <div className="cover">{item.cover ? <img src={item.cover} alt="" loading="lazy" /> : item.title[0]}</div>
        <div className="card-body"><p className="card-meta">{item.format}{item.chapters ? ` · ${item.chapters} chapters` : ""}</p>
          <h3><a href={`https://myanimelist.net/manga/${item.id}`} target="_blank" rel="noreferrer">{item.title}</a></h3></div>
        <div className="card-action"><button className="secondary" disabled={busy || shelf?.some((title) => title.source === `https://myanimelist.net/manga/${item.id}`)}
          onClick={() => add("/reading/catalog", { id: item.id })}>Bookmark</button></div>
      </article>)}</div>}
      {catalog && (query.page > 1 || catalog.hasNext) && <div className="pagination">
        <button className="secondary" disabled={query.page === 1} onClick={() => search({ ...query, page: query.page - 1 })}>← Previous</button>
        <span>Page {query.page}</span><button className="secondary" disabled={!catalog.hasNext || query.page === 20000} onClick={() => search({ ...query, page: query.page + 1 })}>Next →</button>
      </div>}
    </>}
  </section>;
}
