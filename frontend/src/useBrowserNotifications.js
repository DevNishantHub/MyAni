import { useEffect, useState } from "react";

const deviceKey = "myani.pushDevice";

function publicKey(value) {
  const padded = value.replaceAll("-", "+").replaceAll("_", "/").padEnd(Math.ceil(value.length / 4) * 4, "=");
  return Uint8Array.from(atob(padded), (character) => character.charCodeAt(0));
}

export default function useBrowserNotifications(request) {
  const supported = window.isSecureContext && "serviceWorker" in navigator && "PushManager" in window && "Notification" in window;
  const [device, setDevice] = useState(0);
  const [checking, setChecking] = useState(supported);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [feedback, setFeedback] = useState("");

  useEffect(() => {
    if (!supported) return;
    let current = true;
    navigator.serviceWorker.getRegistration("/")
      .then((registration) => registration?.pushManager.getSubscription())
      .then((subscription) => {
        if (!current) return;
        if (subscription && Notification.permission === "granted") setDevice(Number(localStorage.getItem(deviceKey)) || 0);
        else localStorage.removeItem(deviceKey);
      })
      .catch(() => {})
      .finally(() => { if (current) setChecking(false); });
    return () => { current = false; };
  }, [supported]);

  async function run(action) {
    setBusy(true);
    setFeedback("");
    setError("");
    try {
      await action();
    } catch (error) {
      setError(error.message);
    } finally {
      setBusy(false);
    }
  }

  function enable() {
    return run(async () => {
      if (await Notification.requestPermission() !== "granted") {
        throw new Error("Allow notifications in your browser’s site settings to continue.");
      }
      await navigator.serviceWorker.register("/sw.js");
      const registration = await navigator.serviceWorker.ready;
      const { publicKey: key } = await request("/push");
      const subscription = await registration.pushManager.getSubscription() || await registration.pushManager.subscribe({
        userVisibleOnly: true, applicationServerKey: publicKey(key),
      });
      const { endpoint, keys } = subscription.toJSON();
      const data = await request("/push", { method: "POST", body: { endpoint, keys } });
      localStorage.setItem(deviceKey, data.device);
      setDevice(data.device);
      setFeedback("Notifications enabled for this browser.");
    });
  }

  function disable() {
    return run(async () => {
      const registration = await navigator.serviceWorker.getRegistration("/");
      const subscription = await registration?.pushManager.getSubscription();
      if (subscription) await request("/push", { method: "DELETE", body: { endpoint: subscription.endpoint } });
      localStorage.removeItem(deviceKey);
      setDevice(0);
      if (subscription) await subscription.unsubscribe();
      setFeedback("Notifications disabled for this browser.");
    });
  }

  return { device, supported, checking, busy, error, feedback, enable, disable };
}
