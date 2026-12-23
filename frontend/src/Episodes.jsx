import { useEffect, useRef, useState } from "react";

function stateOf(episode) {
  return { sub: episode.sub, dub: episode.dub, skipped: episode.skipped, legacy: episode.legacy };
}

export default function Episodes({ entry, request, onEntry, onClose, fillerOnlyDefault }) {
  const dialog = useRef(null);
  const [page, setPage] = useState(1);
  const [onlyFiller, setOnlyFiller] = useState(fillerOnlyDefault);
  const [result, setResult] = useState(null);
  const [error, setError] = useState("");
  const [loadingError, setLoadingError] = useState("");
  const [attempt, setAttempt] = useState(0);
  const [busy, setBusy] = useState(false);
  const base = `/watchlist/${entry.anime.id}`;

  useEffect(() => {
    const node = dialog.current;
    node.showModal();
    return () => node.close();
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    request(`${base}/episodes?page=${page}`, { signal: controller.signal })
      .then(setResult)
      .catch((error) => {
        if (!controller.signal.aborted) setLoadingError(error.message);
      });
    return () => controller.abort();
  }, [attempt, base, page, request]);

  function changePage(page) {
    setError("");
    setLoadingError("");
    setResult(null);
    setPage(page);
    setAttempt((value) => value + 1);
  }

  async function save(path, body, episode) {
    setBusy(true);
    setError("");
    try {
      const updated = await request(path, { method: "PUT", body });
      onEntry(updated);
      setResult((source) => ({ ...source, entry: updated, episodes: episode === undefined ? source.episodes :
        source.episodes.map((item) => item.number === episode ? { ...item, ...body } : item) }));
    } catch (error) {
      setError(error.message);
    } finally {
      setBusy(false);
    }
  }

  function changeEpisode(episode, action) {
    const state = stateOf(episode);
    if (action === "skip") {
      Object.assign(state, { sub: 0, dub: 0, skipped: true, legacy: false });
    } else if (action === "reset") {
      Object.assign(state, { sub: 0, dub: 0, skipped: false, legacy: false });
    } else {
      state[action]++;
      state.skipped = false;
      state.legacy = false;
    }
    save(`${base}/episodes/${episode.number}`, state, episode.number);
  }

  const rows = result?.episodes.filter((episode) => !onlyFiller || episode.filler);
  return <dialog className="episode-dialog" ref={dialog} aria-labelledby="episodes-title" onCancel={(event) => {
    event.preventDefault();
    if (!busy) onClose();
  }}>
    <div className="dialog-header"><h2 id="episodes-title">Episodes · {entry.anime.title}</h2>
      <button className="icon-button" type="button" aria-label="Close" disabled={busy} onClick={onClose}>×</button></div>
    {loadingError && <p className="error" role="alert">{loadingError} <button className="secondary" onClick={() => changePage(page)}>Try again</button></p>}
    {!result && !loadingError && <p role="status">Loading episodes…</p>}
    {result && <>
      <div className="episode-toolbar">
        <p role="status">{result.entry.progress} watched · {result.entry.skipped} skipped</p>
        <label>Preferred audio <select value={result.entry.audio} disabled={busy} onChange={(event) => save(`${base}/audio`, { audio: event.target.value })}>
          <option value="sub">Sub</option><option value="dub">English dub</option>
        </select></label>
        <label className="check-label"><input type="checkbox" checked={onlyFiller} onChange={(event) => setOnlyFiller(event.target.checked)} /> Filler only</label>
      </div>
      {!result.metadataAvailable && <p className="collection-status">Episode titles and filler labels are temporarily unavailable. You can still log episodes.</p>}
      {error && <p className="error" role="alert">{error}</p>}
      <ol className="episode-list">
        {rows.map((episode) => <li key={episode.number} value={episode.number}>
          <div>
            <strong>Episode {episode.number}{episode.title && ` · ${episode.title}`}</strong>
            <p>{[
              episode.filler && "Filler", episode.recap && "Recap", episode.skipped && "Skipped",
              episode.legacy && "Previously logged · audio unknown",
              episode.sub > 0 && `Sub ×${episode.sub}`, episode.dub > 0 && `Dub ×${episode.dub}`,
            ].filter(Boolean).join(" · ")}</p>
          </div>
          <div className="episode-actions">
            <button className="secondary" disabled={busy || episode.sub >= 1000} onClick={() => changeEpisode(episode, "sub")} aria-label={`Log episode ${episode.number} in Sub`}>+ Sub</button>
            <button className="secondary" disabled={busy || episode.dub >= 1000} onClick={() => changeEpisode(episode, "dub")} aria-label={`Log episode ${episode.number} in Dub`}>+ Dub</button>
            {episode.legacy || episode.sub > 0 || episode.dub > 0 || episode.skipped ?
              <button className="secondary" disabled={busy} onClick={() => changeEpisode(episode, "reset")}>Reset</button> :
              <button className="secondary" disabled={busy} onClick={() => changeEpisode(episode, "skip")} aria-label={`Skip episode ${episode.number}`}>Skip</button>}
          </div>
        </li>)}
      </ol>
      {rows.length === 0 && <p>No episodes match this page.</p>}
      {(result.hasNext || page > 1) && <div className="pagination">
        <button className="secondary" disabled={page === 1 || busy} onClick={() => changePage(page - 1)}>← Previous</button>
        <span>Page {page}</span>
        <button className="secondary" disabled={!result.hasNext || busy} onClick={() => changePage(page + 1)}>Next →</button>
      </div>}
    </>}
  </dialog>;
}
