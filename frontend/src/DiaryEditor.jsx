import { useEffect, useRef, useState } from "react";
import { categories, equalRubric, media, mediaScale, readingMedia, scales } from "./ratings.js";

const localDate = new Intl.DateTimeFormat("en-CA", { year: "numeric", month: "2-digit", day: "2-digit" });
const scoreLabel = new Intl.NumberFormat(undefined, { maximumFractionDigits: 2 });

function today() {
  const parts = Object.fromEntries(localDate.formatToParts(new Date()).map(({ type, value }) => [type, value]));
  return `${parts.year}-${parts.month}-${parts.day}`;
}

export default function DiaryEditor({ edit, selectionDefault, titles, entries, preferences, request, onClose, onSaved }) {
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
