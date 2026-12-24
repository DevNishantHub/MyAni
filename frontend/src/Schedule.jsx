import { useEffect, useState } from "react";
import { EmptyState } from "./Views.jsx";
import { audioOptions, deviceZone, timezoneOptions } from "./preferences.js";

function displayDate(date, timeZone) {
  return new Intl.DateTimeFormat(undefined, { timeZone, dateStyle: "medium", timeStyle: "short" }).format(new Date(date));
}

export default function Schedule({ request, entries, preferences, device }) {
  const [track, setTrack] = useState(preferences.scheduleTrack);
  const [zone, setZone] = useState(preferences.timezone || deviceZone);
  const [schedule, setSchedule] = useState(null);
  const [scheduleError, setScheduleError] = useState("");
  const [reminders, setReminders] = useState([]);
  const [reminderError, setReminderError] = useState("");
  const [feedback, setFeedback] = useState("");
  const [busy, setBusy] = useState(false);
  const [refresh, setRefresh] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    request(`/schedule?track=${track}`, { signal: controller.signal })
      .then(setSchedule)
      .catch((error) => {
        if (!controller.signal.aborted) setScheduleError(error.message);
      });
    request("/reminders", { signal: controller.signal })
      .then(setReminders)
      .catch((error) => {
        if (!controller.signal.aborted) setReminderError(error.message);
      });
    return () => controller.abort();
  }, [refresh, request, track]);

  async function act(work) {
    setBusy(true);
    setReminderError("");
    setFeedback("");
    try {
      await work();
    } catch (error) {
      setReminderError(error.message);
    } finally {
      setBusy(false);
    }
  }

  async function createReminder(body) {
    await request("/reminders", { method: "POST", body: { ...body, device, timezone: zone } });
    setReminders(await request("/reminders"));
    setFeedback("Reminder scheduled.");
  }

  return <section aria-labelledby="schedule-heading">
    <header className="page-heading"><h1 id="schedule-heading">Airing schedule</h1></header>
    <div className="schedule-toolbar">
      <div className="filters view-toggle" role="group" aria-label="Schedule audio">
        {["sub", "dub"].map((value) => <button key={value} aria-pressed={track === value} onClick={() => {
          if (track === value) return;
          setSchedule(null); setScheduleError(""); setTrack(value);
        }}>{audioOptions[value]}</button>)}
      </div>
      <label>Timezone <select value={zone} onChange={(event) => {
        setZone(event.target.value);
      }}>{timezoneOptions(zone).map((name) => <option key={name}>{name}</option>)}</select></label>
    </div>
    {scheduleError ? <EmptyState title="Schedule unavailable" detail={scheduleError}>
      <button className="secondary" onClick={() => { setScheduleError(""); setRefresh((value) => value + 1); }}>Try again</button>
    </EmptyState> : !schedule ? <p role="status">Loading schedule…</p> :
      schedule.items.length === 0 ? <EmptyState title={`No upcoming ${audioOptions[track]} releases reported`} /> :
      <ul className="release-list">{schedule.items.map((item) => <li key={`${item.route}:${item.episodeNumber}:${item.episodeDate}`}>
        <div><strong>{item.title}</strong><p>Episode {item.subtractedEpisodeNumber && item.subtractedEpisodeNumber !== item.episodeNumber ?
          `${item.subtractedEpisodeNumber}–${item.episodeNumber}` : item.episodeNumber} · {displayDate(item.episodeDate, zone)}</p></div>
        <button className="secondary" disabled={!device || busy} onClick={() => act(() => createReminder({
          title: item.title, episode: item.episodeNumber, track, at: item.episodeDate, follow: true,
        }))}>Notify me</button>
      </li>)}</ul>}
    {schedule && <p className="schedule-credit">{schedule.source === "animeschedule" ?
      <a href="https://animeschedule.net" target="_blank" rel="noreferrer">Schedule data from AnimeSchedule.net ↗</a> :
      <a href="https://github.com/RockinChaos/AniSchedule" target="_blank" rel="noreferrer">Community schedule from AniSchedule ↗</a>}
    </p>}
    <div className="result-heading"><h2>Release reminders</h2><a className="secondary" href="#settings/notifications">Notification settings</a></div>
    {reminderError && <p className="error" role="alert">{reminderError}</p>}
    {feedback && <p className="notice" role="status">{feedback}</p>}
    {device > 0 && <form className="reminder-form" onSubmit={(event) => {
      event.preventDefault();
      const form = event.currentTarget;
      const fields = new FormData(form);
      act(async () => {
        await createReminder({ title: fields.get("title"), episode: Number(fields.get("episode")),
          track: fields.get("track"), at: new Date(fields.get("date")).toISOString() });
        form.reset();
      });
    }}>
      <label>Anime title<input name="title" maxLength={300} list="saved-anime" required /></label>
      <datalist id="saved-anime">{entries?.map(({ anime }) => <option key={anime.id} value={anime.title} />)}</datalist>
      <label>Episode<input type="number" name="episode" min="1" max="1000000" required /></label>
      <label>Audio<select name="track" defaultValue={preferences.scheduleTrack}>
        {Object.entries(audioOptions).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
      </select></label>
      <label>Release time ({deviceZone})<input type="datetime-local" name="date" required /></label>
      <button className="primary" disabled={busy}>Add reminder</button>
    </form>}
    {reminders.length > 0 && <ul className="release-list">{reminders.map((item) => <li key={item.id}>
      <div><strong>{item.title}</strong><p>{audioOptions[item.track]} · Episode {item.episode} · {displayDate(item.at, zone)} · {item.state}</p></div>
      <button className="secondary" disabled={busy} onClick={() => act(async () => {
        await request(`/reminders/${item.id}`, { method: "DELETE" });
        setReminders((list) => list.filter((reminder) => reminder.id !== item.id));
      })}>Remove</button>
    </li>)}</ul>}
  </section>;
}
