import { useEffect, useState } from "react";
import { EmptyState, statuses } from "./Views.jsx";
import { AnimeCollection, FranchiseToggle } from "./Franchises.jsx";
import { discoverOrders, formats, watchlistOrders, years } from "./preferences.js";
import { priorities, priorityOrder } from "./organizer.js";
import { searchMinimumMessage, useSearchInput } from "./useSearchInput.js";

const titleOrder = new Intl.Collator(undefined, { sensitivity: "base", numeric: true });
const orderTitles = (a, b) => titleOrder.compare(a.anime.title, b.anime.title);
const listOrders = {
  updated: (a, b) => b.updatedAt.localeCompare(a.updatedAt) || a.anime.id - b.anime.id,
  title: orderTitles,
  score: (a, b) => b.anime.score - a.anime.score || orderTitles(a, b),
  priority: (a, b) => (priorityOrder[b.organizer?.priority] ?? 1) - (priorityOrder[a.organizer?.priority] ?? 1) || orderTitles(a, b),
};
const watchlistPageSize = 24;

export function Watchlist({ preferences, hidden, entries, error, busy, onRetry, onEdit, onIncrement, onEpisodes, onDiary, onAddCustom, request }) {
  const [filter, setFilter] = useState(preferences.watchlistFilter);
  const [sort, setSort] = useState(preferences.watchlistSort);
  const [grouped, setGrouped] = useState(preferences.watchlistView === "grouped");
  const [query, setQuery] = useState("");
  const [priority, setPriority] = useState("");
  const [mood, setMood] = useState("");
  const [pinnedOnly, setPinnedOnly] = useState(false);
  const [page, setPage] = useState(1);
  const [addingCustom, setAddingCustom] = useState(false);
  const [customError, setCustomError] = useState("");
  const planned = filter === "planned";
  const moods = [...new Set(entries?.filter((entry) => entry.status === "planned").flatMap((entry) => entry.organizer?.moods || []))].sort(titleOrder.compare);
  const filtered = entries?.filter((entry) => {
    if (filter !== "all" && entry.status !== filter) return false;
    if (!planned) return true;
    const details = entry.organizer;
    const terms = [entry.anime.title, details?.planNote, ...(details?.moods || [])].join(" ").toLowerCase();
    return (!pinnedOnly || details?.pinned) && (!priority || details?.priority === priority) &&
      (!mood || details?.moods?.includes(mood)) && terms.includes(query.trim().toLowerCase());
  }).sort((a, b) => {
    if (planned) {
      const pinned = Number(Boolean(b.organizer?.pinned)) - Number(Boolean(a.organizer?.pinned));
      if (pinned) return pinned;
    }
    return listOrders[sort](a, b);
  });
  const lastPage = Math.max(1, Math.ceil((filtered?.length || 0) / watchlistPageSize));
  const currentPage = Math.min(page, lastPage);
  const visible = filtered?.slice((currentPage - 1) * watchlistPageSize, currentPage * watchlistPageSize);

  return <section hidden={hidden} aria-labelledby="watchlist-heading">
    <header className="page-heading">
      <h1 id="watchlist-heading">Watchlist</h1>
      <a href="#discover" className="primary">Browse anime <span aria-hidden="true">→</span></a>
    </header>
    <details className="custom-animation">
      <summary>Add donghua or indie web animation</summary>
      <form className="triage-toolbar" onSubmit={async (event) => {
        event.preventDefault();
        const form = event.currentTarget;
        const data = Object.fromEntries(new FormData(form));
        setAddingCustom(true); setCustomError("");
        try {
          await onAddCustom({ ...data, episodes: Number(data.episodes) });
          form.reset();
        } catch (error) { setCustomError(error.message); }
        finally { setAddingCustom(false); }
      }}>
        <label>Animation title<input required name="title" maxLength={300} /></label>
        <label>Animation format<select name="format"><option>Donghua</option><option>Indie web animation</option></select></label>
        <label>Episodes<input type="number" name="episodes" min="0" max="1000000" placeholder="Unknown" /></label>
        <label>Source link<input name="source" type="url" maxLength={1000} placeholder="https://…" /></label>
        <button type="submit" className="secondary" disabled={addingCustom || !entries}>Add animation</button>
      </form>
      {customError && <p className="error" role="alert">{customError}</p>}
    </details>
    <div className="watchlist-toolbar">
      <div className="filters" role="group" aria-label="Filter by watch status">
        {Object.entries({ all: "All anime", ...statuses }).map(([value, label]) =>
          <button type="button" aria-pressed={filter === value} key={value} onClick={() => { setFilter(value); setPage(1); }}>
            {label}{entries && <span>{value === "all" ? entries.length : entries.filter((entry) => entry.status === value).length}</span>}
          </button>)}
      </div>
      <select aria-label="Sort watchlist" value={sort} onChange={(event) => { setSort(event.target.value); setPage(1); }}>
        {Object.entries(watchlistOrders).map(([id, name]) => <option key={id} value={id}>{name}</option>)}
      </select>
      <FranchiseToggle grouped={grouped} onChange={setGrouped} />
    </div>
    {planned && <div className="triage-toolbar" role="group" aria-label="Planned filters">
      <label>Search Planned<input type="search" value={query} onChange={(event) => { setQuery(event.target.value); setPage(1); }} placeholder="Title, note, or mood" /></label>
      <label>Priority<select value={priority} onChange={(event) => { setPriority(event.target.value); setPage(1); }}>
        <option value="">Any priority</option>{Object.entries(priorities).map(([value, name]) => <option key={value} value={value}>{name}</option>)}
      </select></label>
      <label>Mood<select value={mood} onChange={(event) => { setMood(event.target.value); setPage(1); }}>
        <option value="">Any mood</option>{moods.map((value) => <option key={value}>{value}</option>)}
        {mood && !moods.includes(mood) && <option value={mood}>{mood}</option>}
      </select></label>
      <button type="button" className="secondary" aria-pressed={pinnedOnly} onClick={() => { setPinnedOnly(!pinnedOnly); setPage(1); }}>Up Next only</button>
    </div>}
      {error ? <EmptyState title="Could not load your watchlist" detail={error}>
        <button className="secondary" type="button" onClick={onRetry}>Try again</button>
      </EmptyState> : !visible ? <p role="status">Loading your watchlist…</p> : visible.length > 0 ?
        <AnimeCollection anime={visible.map((entry) => entry.anime)} savedEntries={entries} grouped={grouped && !hidden}
          request={request} busy={busy} onEdit={onEdit} onIncrement={onIncrement} onEpisodes={onEpisodes} onDiary={onDiary} /> :
        filter === "all" ? <EmptyState title="Your watchlist is empty" detail="Add a title from the catalog to get started." /> :
        <EmptyState title={`No ${statuses[filter].toLowerCase()} titles`} />}
    {lastPage > 1 && <div className="pagination">
      <button className="secondary" disabled={currentPage === 1} onClick={() => setPage(currentPage - 1)}>← Previous</button>
      <span>Page {currentPage} of {lastPage}</span>
      <button className="secondary" disabled={currentPage === lastPage} onClick={() => setPage(currentPage + 1)}>Next →</button>
    </div>}
  </section>;
}

const sortHeadings = {
  relevance: "Popular anime", popular: "Popular anime", score: "Highest rated anime",
  newest: "Newest releases", title: "Anime by title",
};
export function Discover({ preferences, hidden, request, entries, listError, busy, onAdd, onListRetry }) {
  const { input, updateInput, q, tooShort, pending, submit } = useSearchInput();
  const [search, setSearch] = useState(() => ({
    sort: preferences.discoverSort, type: preferences.discoverFormat, year: preferences.discoverYear, page: 1,
  }));
  const [result, setResult] = useState(null);
  const [error, setError] = useState("");
  const [visited, setVisited] = useState(false);
  const [grouped, setGrouped] = useState(preferences.discoverView === "grouped");
  const { sort, type, year, page } = search;
  const active = visited || !hidden;

  useEffect(() => {
    if (!active || tooShort || pending) return;
    const controller = new AbortController();
    const params = new URLSearchParams({ ...search, q });
    request(`/anime?${params}`, { signal: controller.signal })
      .then((data) => {
        if (!controller.signal.aborted) setResult(data);
      })
      .catch((error) => {
        if (!controller.signal.aborted && error.status !== 401) setError(error.message);
      });
    return () => controller.abort();
  }, [active, pending, q, request, search, tooShort]);

  useEffect(() => {
    if (!hidden) setVisited(true);
  }, [hidden]);

  function runSearch(params) {
    setResult(null);
    setError("");
    setSearch(params);
  }

  function changeTitle(value) {
    if (updateInput(value)) runSearch({ ...search, page: 1 });
  }

  const hasNext = result?.hasNext && page < 20000;
  const total = result ? result.total || result.items.length : 0;

  return <section hidden={hidden} aria-labelledby="discover-heading">
    <header className="page-heading"><h1 id="discover-heading">Anime</h1></header>
    <div className="catalog-toolbar">
      <form className="search-form" role="search" onSubmit={(event) => {
        event.preventDefault();
        if (tooShort) return;
        submit();
        runSearch({ ...search, page: 1 });
      }}>
        <label className="sr-only" htmlFor="anime-title">Anime title</label>
        <input id="anime-title" type="search" maxLength={300} placeholder="Search titles, e.g. Cowboy Bebop" value={input}
          aria-describedby={tooShort ? "anime-search-minimum" : undefined} onChange={(event) => changeTitle(event.target.value)} />
        <button type="submit" className="primary" disabled={tooShort}>Search</button>
      </form>
      <div className="catalog-filters" role="group" aria-label="Catalog filters">
        <label>Format<select value={type} onChange={(event) => runSearch({ ...search, type: event.target.value, page: 1 })}>
          {Object.entries(formats).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
        </select></label>
        <label>Year<select value={year} onChange={(event) => runSearch({ ...search, year: event.target.value, page: 1 })}>
          <option value="">All years</option>{years.map((value) => <option key={value} value={value}>{value}</option>)}
        </select></label>
        <label>Sort by<select value={sort} onChange={(event) => runSearch({ ...search, sort: event.target.value, page: 1 })}>
          {Object.entries(discoverOrders).map(([id, name]) => <option key={id} value={id}>{id === "relevance" && q && !tooShort ? "Best match" : name}</option>)}
        </select></label>
      </div>
    </div>
    {listError && <p className="error" role="alert">Could not load your watchlist. <button className="secondary" onClick={onListRetry}>Try again</button></p>}
    <div className="result-heading">
      <h2>{q ? tooShort ? "Search anime" : `Results for “${q}”` : sortHeadings[sort]}</h2>
      <div className="result-options">
        {result && <span>{total.toLocaleString()} {total === 1 ? "title" : "titles"}</span>}
        <FranchiseToggle grouped={grouped} onChange={setGrouped} />
      </div>
    </div>
    {(q || type || year) && <div className="applied-filters" aria-label="Applied filters">
      {q && <button type="button" aria-label={`Clear search for ${q}`} onClick={() => changeTitle("")}>{q} <span aria-hidden="true">×</span></button>}
      {type && <button type="button" aria-label={`Clear format ${formats[type]}`} onClick={() => runSearch({ ...search, type: "", page: 1 })}>{formats[type]} <span aria-hidden="true">×</span></button>}
      {year && <button type="button" aria-label={`Clear year ${year}`} onClick={() => runSearch({ ...search, year: "", page: 1 })}>{year} <span aria-hidden="true">×</span></button>}
    </div>}
    <div aria-live="polite">
      {tooShort ? <p id="anime-search-minimum">{searchMinimumMessage}</p>
        : error ? <EmptyState title="Could not load anime" detail={error}>
        <button type="button" className="secondary" onClick={() => runSearch({ ...search })}>Try again</button>
      </EmptyState> : !result ? <p>{q ? "Searching anime…" : "Loading anime…"}</p> : result.items.length > 0 ?
        <AnimeCollection anime={result.items} savedEntries={entries} grouped={grouped && !hidden} request={request}
          busy={busy} onAdd={onAdd} /> :
        <EmptyState title="No anime found" detail="Try a different title or sort order." />}
    </div>
    {result && (page > 1 || hasNext) && <div className="pagination">
      <button className="secondary" disabled={page === 1} onClick={() => runSearch({ ...search, page: page - 1 })}>← Previous</button>
      <span>Page {page}</span>
      <button className="secondary" disabled={!hasNext} onClick={() => runSearch({ ...search, page: page + 1 })}>Next →</button>
    </div>}
  </section>;
}
