import { useState } from "react";
import { themes } from "./preferences.js";
import "./home.css";

const prints = {
  light: {
    file: "red-fuji-hokusai.jpg", width: 599, height: 413, objectId: 36490,
    title: "South Wind, Clear Sky (Red Fuji)", credit: "Katsushika Hokusai · ca. 1830–32",
    alt: "Red Mount Fuji rises above a dark forest under thin bands of white clouds",
  },
  kanagawa: {
    file: "great-wave-hokusai.jpg", width: 600, height: 405, objectId: 56353,
    title: "The Great Wave off Kanagawa", credit: "Katsushika Hokusai · ca. 1830–32",
    alt: "A curling blue wave towers over boats with Mount Fuji in the distance",
  },
  "tokyo-night": {
    file: "full-moon-takanawa-hiroshige.jpg", width: 600, height: 408, objectId: 45293,
    title: "Full Moon at Takanawa", credit: "Utagawa Hiroshige · ca. 1831",
    alt: "Geese fly across a full moon above the curved shoreline and boats at Takanawa",
  },
  "rose-pine": {
    file: "cherry-blossoms-arashiyama-hiroshige.jpg", width: 599, height: 388, objectId: 36515,
    title: "Cherry Blossoms at Arashiyama", credit: "Utagawa Hiroshige · ca. 1834",
    alt: "Pale cherry blossoms overhang a blue river as two people guide a log raft",
  },
  dark: {
    file: "autumn-moon-ishiyama-hiroshige.jpg", width: 600, height: 417, objectId: 56898,
    title: "The Autumn Full Moon at Ishiyama", credit: "Utagawa Hiroshige · ca. 1832",
    alt: "A full moon shines above the dark wooded hills and calm water at Ishiyama",
  },
};

export default function Home({ preferences, activeTheme, deviceTheme, onChangeTheme }) {
  const [savingTheme, setSavingTheme] = useState(false);
  const [themeError, setThemeError] = useState("");
  const sitePage = preferences.startPage === "home" ? "discover" : preferences.startPage;
  const print = prints[activeTheme];

  async function chooseTheme(theme) {
    if (savingTheme || theme === preferences.theme) return;
    setSavingTheme(true);
    setThemeError("");
    try {
      await onChangeTheme(theme);
    } catch (error) {
      setThemeError(error.message);
    } finally {
      setSavingTheme(false);
    }
  }

  return <div className="home">
    <header className="home-topbar">
      <button className="icon-button home-theme-toggle" type="button" popoverTarget="home-palette"
        aria-label="Change color theme" title="Change color theme">
        <span className="home-theme-icon" aria-hidden="true" />
      </button>
      <a className="primary" href={`#${sitePage}`}>Go to site <span aria-hidden="true">→</span></a>
      <section id="home-palette" className="home-palette" popover="auto" aria-labelledby="home-palette-heading">
        <h2 id="home-palette-heading">Color theme</h2>
        <div className="home-swatches" role="group" aria-labelledby="home-palette-heading" aria-busy={savingTheme}>
          {Object.entries(themes).map(([theme, name]) => <button key={theme} type="button"
            className="home-theme" data-palette={theme} aria-pressed={preferences.theme === theme}
            aria-disabled={savingTheme} onClick={() => chooseTheme(theme)}>
            <span className="home-swatch" aria-hidden="true" />{name}
          </button>)}
        </div>
        {deviceTheme && <p className="home-theme-status" role="status">Theme saved in this browser.</p>}
        {themeError && <p className="error" role="alert">{themeError}</p>}
      </section>
    </header>
    <main className="home-hero" aria-labelledby="home-heading">
      <div className="home-hero-copy">
        <p className="home-kicker">MyAni</p>
        <h1 id="home-heading">Track anime<br /><em>and manga.</em></h1>
        <p className="home-intro">Keep a watchlist and reading shelf, record episode and chapter progress, rate titles in your diary, and see when new anime episodes air.</p>
      </div>
      <figure className="home-print">
        <img src={`/${print.file}`} width={print.width} height={print.height} alt={print.alt} fetchPriority="high" />
        <figcaption>
          <a href={`https://www.metmuseum.org/art/collection/search/${print.objectId}`} target="_blank" rel="noreferrer">{print.title} <span aria-hidden="true">↗</span></a>
          <span>{print.credit}</span>
        </figcaption>
      </figure>
      <span className="home-print-label" lang="ja" aria-hidden="true">浮世絵</span>
    </main>
  </div>;
}
