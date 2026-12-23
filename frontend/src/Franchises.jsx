import { useEffect, useState } from "react";
import { AnimeCard } from "./Views.jsx";

function groupFranchises(anime, batches) {
  const nodes = new Map();
  const neighbors = new Map();
  const children = new Set();
  for (const batch of batches) {
    for (const item of batch.items) {
      if (!nodes.has(item.id) || item.year) nodes.set(item.id, item);
    }
    for (const { parent, child } of batch.links) {
      if (!neighbors.has(parent)) neighbors.set(parent, new Set());
      if (!neighbors.has(child)) neighbors.set(child, new Set());
      neighbors.get(parent).add(child);
      neighbors.get(child).add(parent);
      children.add(child);
    }
  }
  for (const item of anime) nodes.set(item.id, item);
  const visited = new Set();
  const ordered = (a, b) => (a.year || Infinity) - (b.year || Infinity) || a.id - b.id;
  const groups = [];
  for (const seed of anime) {
    if (visited.has(seed.id)) continue;
    visited.add(seed.id);
    const stack = [seed.id];
    const members = [];
    while (stack.length) {
      const id = stack.pop();
      if (nodes.has(id)) members.push(nodes.get(id));
      for (const adjacent of neighbors.get(id) || []) {
        if (visited.has(adjacent)) continue;
        visited.add(adjacent);
        stack.push(adjacent);
      }
    }
    members.sort(ordered);
    groups.push({ parent: members.find((item) => !children.has(item.id)) || members[0], members, seed });
  }
  return groups;
}

export function FranchiseToggle({ grouped, onChange }) {
  return <div className="filters view-toggle" role="group" aria-label="Franchise view">
    <button type="button" aria-pressed={!grouped} onClick={() => onChange(false)}>Split</button>
    <button type="button" aria-pressed={grouped} onClick={() => onChange(true)}>Grouped</button>
  </div>;
}

export function AnimeCollection({ anime, grouped, request, savedEntries, busy, onAdd, onEdit, onIncrement, onEpisodes, onDiary }) {
  const watchlist = Boolean(onEdit);
  const className = watchlist ? "watchlist-rows" : "grid";
  const ids = anime.filter((item) => !item.custom).map((item) => item.id).join(",");
  const [result, setResult] = useState(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    if (!grouped || !ids || result?.ids === ids) return;
    const controller = new AbortController();
    const { signal } = controller;
    const all = ids.split(",");
    async function load() {
      const batches = [];
      for (let start = 0; start < all.length; start += 25) {
        batches.push(await request(`/franchises?ids=${all.slice(start, start + 25).join(",")}`, { signal }));
      }
      if (!signal.aborted) setResult({ ids, batches });
    }
    load().catch((error) => {
      if (!signal.aborted) setResult({ ids, error: error.message });
    });
    return () => controller.abort();
  }, [grouped, ids, request, result, attempt]);

  const saved = new Map(savedEntries?.map((entry) => [entry.anime.id, entry]));
  function card(item) {
    const entry = saved.get(item.id);
    return <AnimeCard key={item.id} anime={entry?.anime || item} entry={watchlist ? entry : undefined} saved={Boolean(entry)}
      organizer={entry?.organizer} busy={busy.has(item.id)} addDisabled={!savedEntries}
      onAdd={onAdd} onEdit={onEdit} onIncrement={onIncrement} onEpisodes={onEpisodes} onDiary={onDiary} />;
  }
  const canGroup = grouped && Boolean(ids);
  const ready = canGroup && result?.ids === ids;
  if (!ready || result.error) return <>
    {canGroup && (!ready ? <p className="collection-status" role="status">Finding related releases…</p> :
      <p className="error" role="status">{result.error} <button type="button" className="secondary" onClick={() => {
        setResult(null); setAttempt((value) => value + 1);
      }}>Retry grouping</button></p>)}
    <div className={className}>{anime.map(card)}</div>
  </>;

  const matches = new Set(anime.map((item) => item.id));
  const groups = groupFranchises(anime, result.batches);
  return <div className={className}>{groups.map(({ parent, members, seed }) => {
    const releases = watchlist ? members.filter((item) => matches.has(item.id)) : members;
    if (releases.length < 2) return card(seed);
    return <details key={parent.id} className="franchise-card">
      <summary>
        {parent.image && <img src={parent.image} alt="" loading="lazy" />}
        <span><strong>{parent.title}</strong><span>{releases.length} {watchlist ? "saved releases" : "related releases"}</span></span>
      </summary>
      <div className={watchlist ? "franchise-watchlist" : "franchise-releases"}>{releases.map(card)}</div>
    </details>;
  })}</div>;
}
