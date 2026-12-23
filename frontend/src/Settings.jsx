import { useEffect, useRef, useState } from "react";
import { audioOptions, deviceZone, discoverOrders, formats, timezoneOptions, watchlistOrders, years } from "./preferences.js";
import { statuses } from "./Views.jsx";
import { categories, equalRubric, media, mediaScale, scales } from "./ratings.js";

const themes = { light: "Light", dark: "Dark", system: "Match device" };
const pages = { discover: "Discover", watchlist: "Watchlist", schedule: "Schedule", diary: "Diary", reading: "Reading" };
const views = { split: "Split", grouped: "Grouped" };
const yearOptions = [["", "All years"], ...years.map((year) => [String(year), year])];

function Select({ label, value, options, onChange }) {
  const choices = Array.isArray(options) ? options : Object.entries(options);
  return <label className="setting-field">{label}
    <select value={value} onChange={(event) => onChange(event.target.value)}>
      {choices.map(([value, label]) => <option key={value} value={value}>{label}</option>)}
    </select>
  </label>;
}

export default function Settings({ user, preferences, request, onSave, notifications, focusNotifications }) {
  const [draft, setDraft] = useState(preferences);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);
  const notificationPanel = useRef(null);
  const changed = Object.keys(draft).some((key) => draft[key] !== preferences[key]);

  useEffect(() => {
    if (focusNotifications) notificationPanel.current?.focus();
  }, [focusNotifications]);

  function change(key, value) {
    setDraft((prior) => ({ ...prior, [key]: value }));
    setSaved(false);
    setError("");
  }

  function field(key, label, options) {
    return <Select label={label} value={draft[key]} options={options} onChange={(value) => change(key, value)} />;
  }

  async function submit(event) {
    event.preventDefault();
    if (!changed) return;
    setBusy(true);
    setError("");
    try {
      const settings = await request("/settings", { method: "PUT", body: draft });
      onSave(settings);
      setDraft(settings);
      setSaved(true);
    } catch (error) {
      setError(error.message);
    } finally {
      setBusy(false);
    }
  }

  const availableZones = [["", `Match device (${deviceZone})`], ...timezoneOptions(draft.timezone).map((zone) => [zone, zone])];
  return <section className="settings" aria-labelledby="settings-heading">
    <header className="page-heading"><h1 id="settings-heading">Profile &amp; settings</h1>
      <div className="episode-actions"><a className="secondary" href="#profile">Profile builder</a><a className="secondary" href="#data">Data &amp; sync</a></div>
    </header>
    <form className="settings-form" onSubmit={submit}>
      <fieldset disabled={busy}>
        <legend>Profile</legend>
        <div className="settings-fields">
          <label className="setting-field">Display name
            <input autoComplete="nickname" value={draft.displayName} maxLength={60}
              onChange={(event) => change("displayName", event.target.value)} />
          </label>
          <label className="setting-field">Sign-in email<input type="email" value={user.email} readOnly /></label>
        </div>
      </fieldset>
      <fieldset disabled={busy}>
        <legend>Appearance</legend>
        <div className="settings-fields">
          {field("theme", "Theme", themes)}
          {field("startPage", "Start page", pages)}
        </div>
      </fieldset>
      <fieldset disabled={busy}>
        <legend>Discover defaults</legend>
        <div className="settings-fields">
          {field("discoverView", "Discover view", views)}
          {field("discoverSort", "Discover sort", discoverOrders)}
          {field("discoverFormat", "Default format", formats)}
          {field("discoverYear", "Default release year", yearOptions)}
        </div>
      </fieldset>
      <fieldset disabled={busy}>
        <legend>Watchlist defaults</legend>
        <div className="settings-fields">
          {field("watchlistView", "Watchlist view", views)}
          {field("watchlistSort", "Watchlist sort", watchlistOrders)}
          {field("watchlistFilter", "Default watch status", { all: "All anime", ...statuses })}
          {field("audio", "Audio for new watchlist entries", audioOptions)}
          <label className="check-label"><input type="checkbox" checked={draft.fillerOnly}
            onChange={(event) => change("fillerOnly", event.target.checked)} /> Show filler only when opening episodes</label>
        </div>
      </fieldset>
      <fieldset disabled={busy}>
        <legend>Schedule defaults</legend>
        <div className="settings-fields">
          {field("scheduleTrack", "Schedule audio", audioOptions)}
          {field("timezone", "Default timezone", availableZones)}
        </div>
      </fieldset>
      <fieldset disabled={busy}>
        <legend>Rating defaults</legend>
        <div className="settings-fields">
          {["anime", "manga", "novel"].map((type) => <Select key={type} label={`${media[type]} rating scale`}
            value={draft[mediaScale[type]]} options={scales} onChange={(value) => change(mediaScale[type], value)} />)}
        </div>
      </fieldset>
      <fieldset disabled={busy}>
        <legend>Weighted anime rubrics</legend>
        <p className="collection-status">Equal weights is built in. Add a named preset for a genre or review style.</p>
        {(draft.rubrics || []).map((rubric, index) => <div className="rubric-settings" key={index}>
          <label className="setting-field">Preset name<input required maxLength={40} value={rubric.name}
            onChange={(event) => change("rubrics", draft.rubrics.map((item, i) => i === index ? { ...item, name: event.target.value } : item))} /></label>
          <div className="rubric-fields">
            {categories.map((category, column) => <label className="setting-field" key={category}>{category} weight
              <input required type="number" min="0" max="100" value={rubric.weights[column]} onChange={(event) => {
                const weight = event.target.value === "" ? "" : Number(event.target.value);
                change("rubrics", draft.rubrics.map((item, i) => i === index ? { ...item,
                  weights: item.weights.map((value, j) => j === column ? weight : value) } : item));
              }} />
            </label>)}
          </div>
          <button className="secondary" type="button" onClick={() => change("rubrics", draft.rubrics.filter((_, i) => i !== index))}>Remove preset</button>
        </div>)}
        <button className="secondary" type="button" disabled={(draft.rubrics?.length || 0) >= 8}
          onClick={() => change("rubrics", [...(draft.rubrics || []), { name: "", weights: [...equalRubric.weights] }])}>Add rubric preset</button>
      </fieldset>
      {error && <p className="error" role="alert">{error}</p>}
      {saved && <p className="notice" role="status">Settings saved.</p>}
      <div className="settings-actions"><button type="submit" className="primary" disabled={!changed || busy}>{busy ? "Saving…" : "Save settings"}</button></div>
    </form>
    <section className="notification-settings" aria-labelledby="notification-settings-heading" ref={notificationPanel} tabIndex={-1}>
      <h2 id="notification-settings-heading">Browser notifications</h2>
      {notifications.checking ? <p role="status">Checking this browser…</p> : notifications.device ?
        <p>Enabled on this browser. Turning them off clears its scheduled reminders.</p> :
        <p>{notifications.supported ? "Enable notifications here, then add release reminders in Schedule." :
          "Browser notifications require Web Push support and HTTPS or localhost."}</p>}
      {notifications.supported && <button className="secondary" type="button" disabled={notifications.busy || notifications.checking}
        onClick={notifications.device ? notifications.disable : notifications.enable}>
        {notifications.device ? "Disable browser notifications" : "Enable browser notifications"}
      </button>}
      {notifications.error && <p className="error" role="alert">{notifications.error}</p>}
      {notifications.feedback && <p className="notice" role="status">{notifications.feedback}</p>}
    </section>
  </section>;
}
