import { useEffect, useRef, useState } from "react";
import { audioOptions, deviceZone, discoverOrders, formats, timezoneOptions, watchlistOrders, years } from "./preferences.js";
import { statuses } from "./Views.jsx";

const themes = { light: "Light", dark: "Dark", system: "Match device" };
const pages = { discover: "Discover", watchlist: "Watchlist", schedule: "Schedule" };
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
