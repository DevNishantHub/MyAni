import { useCallback, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react";
import { api } from "./api.js";
import { Brand, EditDialog, SignIn } from "./Views.jsx";
import { Discover, Watchlist } from "./Library.jsx";
import Episodes from "./Episodes.jsx";
import Schedule from "./Schedule.jsx";
import Settings from "./Settings.jsx";
import Diary from "./Diary.jsx";
import Profile, { SharedProfile } from "./Profile.jsx";
import DataSync from "./DataSync.jsx";
import Reading from "./Reading.jsx";
import Home from "./Home.jsx";
import { themes } from "./preferences.js";
import useBrowserNotifications from "./useBrowserNotifications.js";

const deviceThemeKey = "myani.deviceTheme";
const isCustomTheme = (theme) => Object.hasOwn(themes, theme) && !["light", "dark", "system"].includes(theme);
const systemColorScheme = "(prefers-color-scheme: dark)";

function subscribeToSystemTheme(onChange) {
  const system = window.matchMedia(systemColorScheme);
  system.addEventListener("change", onChange);
  return () => system.removeEventListener("change", onChange);
}

function systemPrefersDark() {
  return window.matchMedia(systemColorScheme).matches;
}

export default function App() {
  const [hash, setHash] = useState(() => window.location.hash.slice(1));
  useEffect(() => {
    const update = () => setHash(window.location.hash.slice(1));
    window.addEventListener("hashchange", update);
    return () => window.removeEventListener("hashchange", update);
  }, []);
  if (hash.startsWith("share/")) return <SharedProfile key={hash} shareKey={hash.slice(6)} />;
  return <MyAni hash={hash} />;
}

function MyAni({ hash }) {
  const [session, setSession] = useState({ loading: true });
  const [theme, setTheme] = useState(() => localStorage.getItem("myani.theme") || "light");
  const darkSystem = useSyncExternalStore(subscribeToSystemTheme, systemPrefersDark);
  const activeTheme = theme === "system" ? (darkSystem ? "dark" : "light")
    : Object.hasOwn(themes, theme) ? theme : "light";

  useLayoutEffect(() => {
    document.documentElement.dataset.theme = activeTheme;
  }, [activeTheme]);

  useEffect(() => {
    const controller = new AbortController();
    api("/auth/me", { signal: controller.signal })
      .then((user) => setSession({ user }))
      .catch((error) => {
        if (!controller.signal.aborted) setSession({ error: error.status === 401 ? "" : error.message });
      });
    return () => controller.abort();
  }, []);

  const signOut = useCallback((error = "") => setSession({ error }), []);

  if (session.loading) return <p className="boot" role="status">Loading MyAni…</p>;
  if (session.user) return <OwnerWorkspace hash={hash} user={session.user} onSignOut={signOut} activeTheme={activeTheme} setTheme={setTheme} />;

  return <SignIn error={session.error} onSignIn={async (body) => {
    const user = await api("/auth/login", { method: "POST", body });
    setSession({ user });
  }} />;
}

function OwnerWorkspace({ hash, user, onSignOut, activeTheme, setTheme }) {
  const [serverPreferences, setServerPreferences] = useState(null);
  const [deviceTheme, setDeviceTheme] = useState("");
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  const preferences = deviceTheme ? { ...serverPreferences, theme: deviceTheme } : serverPreferences;
  const route = hash.split("/")[0];
  const view = ["home", "discover", "watchlist", "schedule", "diary", "settings", "reading", "profile", "data"].includes(route)
    ? route : preferences?.startPage;

  const request = useCallback(async (path, options) => {
    try {
      return await api(path, options);
    } catch (error) {
      if (error.status === 401 && !options?.signal?.aborted) onSignOut("Your session ended. Please sign in again.");
      throw error;
    }
  }, [onSignOut]);

  const applyPreferences = useCallback((settings, localTheme = "") => {
    setServerPreferences(settings);
    setDeviceTheme(localTheme);
    const theme = localTheme || settings.theme;
    setTheme(theme);
    localStorage.setItem("myani.theme", theme);
    if (localTheme) localStorage.setItem(deviceThemeKey, localTheme);
    else localStorage.removeItem(deviceThemeKey);
    return localTheme ? { ...settings, theme } : settings;
  }, [setTheme]);

  useEffect(() => {
    const controller = new AbortController();
    request("/settings", { signal: controller.signal })
      .then((settings) => {
        if (controller.signal.aborted) return;
        const localTheme = localStorage.getItem(deviceThemeKey);
        applyPreferences(settings, isCustomTheme(localTheme) && !isCustomTheme(settings.theme) ? localTheme : "");
      })
      .catch((error) => { if (!controller.signal.aborted && error.status !== 401) setError(error.message); });
    return () => controller.abort();
  }, [applyPreferences, attempt, request]);

  useEffect(() => {
    if (hash !== "settings/notifications") window.scrollTo(0, 0);
  }, [view, hash]);

  async function savePreferences(draft, { themeOnly = false } = {}) {
    const save = (body) => request("/settings", { method: "PUT", body });
    if (themeOnly && draft.theme === serverPreferences.theme) return applyPreferences(serverPreferences);
    try {
      return applyPreferences(await save(draft));
    } catch (error) {
      if (!isCustomTheme(draft.theme) || error.status !== 400 || error.message !== "One or more selected defaults are invalid.") throw error;
      // Older servers only accept their built-in themes. Keep other settings on the account.
      const settings = themeOnly ? serverPreferences : await save({ ...draft, theme: serverPreferences.theme });
      return applyPreferences(settings, draft.theme);
    }
  }

  if (error) return <div className="boot"><p className="error" role="alert">{error}</p>
    <button className="secondary" onClick={() => { setError(""); setAttempt((value) => value + 1); }}>Retry loading settings</button>
  </div>;
  if (!preferences) return <p className="boot" role="status">Loading settings…</p>;
  if (view === "home") return <Home preferences={preferences} activeTheme={activeTheme} deviceTheme={deviceTheme}
    onChangeTheme={(theme) => savePreferences({ ...serverPreferences, theme }, { themeOnly: true })} />;
  return <Dashboard hash={hash} view={view} user={user} onSignOut={onSignOut} request={request}
    preferences={preferences} onSavePreferences={savePreferences} />;
}

function Dashboard({ hash, view, user, onSignOut, request, preferences, onSavePreferences }) {
  const [entries, setEntries] = useState(null);
  const [listError, setListError] = useState("");
  const [listAttempt, setListAttempt] = useState(0);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(new Set());
  const [editing, setEditing] = useState(null);
  const [editError, setEditError] = useState("");
  const [episodeEntry, setEpisodeEntry] = useState(null);
  const [leaving, setLeaving] = useState(false);
  const pending = useRef(new Map());
  const notifications = useBrowserNotifications(request);

  useEffect(() => {
    const requests = pending.current;
    return () => {
      for (const controller of requests.values()) controller.abort();
      requests.clear();
    };
  }, []);

  useEffect(() => {
    if (!notice) return;
    const timer = window.setTimeout(() => setNotice(""), 3500);
    return () => window.clearTimeout(timer);
  }, [notice]);

  useEffect(() => {
    const controller = new AbortController();
    request("/watchlist", { signal: controller.signal })
      .then((data) => {
        if (!controller.signal.aborted) setEntries(data);
      })
      .catch((error) => {
        if (!controller.signal.aborted && error.status !== 401) setListError(error.message);
      });
    return () => controller.abort();
  }, [listAttempt, request]);

  function reloadList() {
    setListError("");
    setListAttempt((count) => count + 1);
  }

  async function mutate(id, work, report = setError) {
    const requests = pending.current;
    if (requests.has(id)) return;
    const controller = new AbortController();
    requests.set(id, controller);
    setBusy(new Set(requests.keys()));
    report("");
    try {
      await work(controller.signal);
    } catch (error) {
      if (!controller.signal.aborted && error.status !== 401) report(error.message);
    } finally {
      if (!controller.signal.aborted) {
        requests.delete(id);
        setBusy(new Set(requests.keys()));
      }
    }
  }

  function saveEntry(entry) {
    setEntries((items) => [entry, ...items.filter((item) => item.anime.id !== entry.anime.id)]);
  }

  function add(anime) {
    mutate(anime.id, async (signal) => {
      const entry = await request("/watchlist", { method: "POST", body: { id: anime.id }, signal });
      if (signal.aborted) return;
      saveEntry(entry);
      setNotice(`Added ${entry.anime.title} to your watchlist.`);
    });
  }

  async function addCustom(body) {
    const entry = await request("/watchlist/custom", { method: "POST", body });
    saveEntry(entry);
    setNotice(`Added ${entry.anime.title} to your watchlist.`);
  }

  function update(entry, status, progress, organizer) {
    mutate(entry.anime.id, async (signal) => {
      const updated = await request(`/watchlist/${entry.anime.id}`, { method: "PUT", body: { status, progress, organizer }, signal });
      if (signal.aborted) return;
      saveEntry(updated);
      setEditing(null);
      setNotice(`Updated ${updated.anime.title}.`);
    }, setEditError);
  }

  function increment(entry) {
    mutate(entry.anime.id, async (signal) => {
      const updated = await request(`/watchlist/${entry.anime.id}/episodes/next`, { method: "POST", signal });
      if (signal.aborted) return;
      saveEntry(updated);
      setNotice(updated.status === "completed" ? `Completed ${updated.anime.title}.` : `Logged an episode of ${updated.anime.title}.`);
    });
  }

  function remove(entry) {
    mutate(entry.anime.id, async (signal) => {
      await request(`/watchlist/${entry.anime.id}`, { method: "DELETE", signal });
      if (signal.aborted) return;
      setEntries((items) => items.filter((item) => item.anime.id !== entry.anime.id));
      setEditing(null);
      setNotice(`Removed ${entry.anime.title} from your watchlist.`);
    }, setEditError);
  }

  async function logout() {
    setLeaving(true);
    try {
      await api("/auth/logout", { method: "POST" });
      onSignOut();
    } catch (error) {
      if (error.status === 401) onSignOut();
      else setError(error.message);
    } finally {
      setLeaving(false);
    }
  }

  return <div className="app">
    <a className="skip-link" href="#workspace" onClick={(event) => {
      event.preventDefault();
      document.getElementById("workspace").focus();
    }}>Skip to content</a>
    <header className="site-header">
      <div className="site-header-inner">
        <Brand link />
        <nav className="nav" aria-label="Main navigation">
          <a href="#home">Home</a>
          <a href="#discover" aria-current={view === "discover" ? "page" : undefined}>Anime</a>
          <a href="#reading" aria-current={view === "reading" ? "page" : undefined}>Manga</a>
          <a href="#watchlist" aria-current={view === "watchlist" ? "page" : undefined}>Watchlist</a>
          <a href="#schedule" aria-current={view === "schedule" ? "page" : undefined}>Schedule</a>
          <a href="#diary" aria-current={view === "diary" ? "page" : undefined}>Diary</a>
          <a href="#settings" aria-current={["settings", "profile", "data"].includes(view) ? "page" : undefined}>Settings</a>
        </nav>
        <div className="account">
          {preferences.displayName && <span className="account-name" title={preferences.displayName}>{preferences.displayName}</span>}
          <button className="secondary" type="button" title={user.email} disabled={leaving} onClick={logout}>Sign out</button>
        </div>
      </div>
    </header>
    <main className="workspace" id="workspace" tabIndex={-1}>
      {error && <p className="error" role="alert">{error}</p>}
      {notice && <div className="notice" role="status">{notice}</div>}
      <Watchlist key={`${preferences.watchlistView}/${preferences.watchlistSort}/${preferences.watchlistFilter}`}
        preferences={preferences} hidden={view !== "watchlist"} entries={entries} error={listError} busy={busy}
        request={request} onRetry={reloadList} onIncrement={increment} onEpisodes={setEpisodeEntry} onAddCustom={addCustom}
        onDiary={(entry) => { window.location.hash = `#diary/${entry.anime.id}`; }}
        onEdit={(entry) => { setEditError(""); setEditing(entry); }} />
      <Discover key={`${preferences.discoverView}/${preferences.discoverSort}/${preferences.discoverFormat}/${preferences.discoverYear}`}
        preferences={preferences} hidden={view !== "discover"} request={request} entries={entries} listError={listError}
        busy={busy} onAdd={add} onListRetry={reloadList} />
      {view === "schedule" && <Schedule request={request} entries={entries} preferences={preferences} device={notifications.device} />}
      {view === "diary" && <Diary request={request} entries={entries} preferences={preferences} animeId={Number(hash.split("/")[1]) || 0} />}
      {view === "reading" && <Reading request={request} />}
      {view === "profile" && <Profile request={request} />}
      {view === "data" && <DataSync request={request} onImport={reloadList} />}
      {view === "settings" && <Settings user={user} preferences={preferences} request={request}
        onSave={onSavePreferences} notifications={notifications} focusNotifications={hash === "settings/notifications"} />}
    </main>
    <footer className="site-footer"><span>MyAni</span><a href="https://api.tenrai.org/documentation" target="_blank" rel="noreferrer">Anime data from Tenrai ↗</a></footer>
    {editing && <EditDialog key={editing.anime.id} entry={editing} busy={busy.has(editing.anime.id)} error={editError} request={request}
      onClose={() => setEditing(null)} onSave={(status, progress, organizer) => update(editing, status, progress, organizer)}
      onRemove={() => remove(editing)} />}
    {episodeEntry && <Episodes key={episodeEntry.anime.id} entry={episodeEntry} request={request}
      fillerOnlyDefault={preferences.fillerOnly} onEntry={saveEntry} onClose={() => setEpisodeEntry(null)} />}
  </div>;
}
