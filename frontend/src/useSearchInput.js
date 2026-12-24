import { useEffect, useState } from "react";

export const searchMinimumMessage = "Enter at least 3 characters to search.";

export function useSearchInput() {
  const [input, setInput] = useState("");
  const [settledQuery, setSettledQuery] = useState(null);
  const q = input.trim();
  const tooShort = q !== "" && [...q].length < 3;
  const pending = q !== "" && !tooShort && q !== settledQuery;

  useEffect(() => {
    if (!pending) return;
    const timer = setTimeout(() => setSettledQuery(q), 300);
    return () => clearTimeout(timer);
  }, [pending, q]);

  function updateInput(value) {
    setInput(value);
    if (value.trim() === q) return false;
    setSettledQuery(null);
    return true;
  }

  return { input, updateInput, q, tooShort, pending, submit: () => setSettledQuery(q) };
}
