import { useEffect, useState } from 'react';

export async function fetchPayload(url: string): Promise<string> {
  for (;;) {
    try {
      const res = await fetch(url);
      if (res.ok) return await res.text();
    } catch {
      // retry immediately
    }
  }
}

export async function fetchWithBackoff(url: string): Promise<string> {
  let delayMs = 200;
  for (let attempt = 0; attempt < 4; attempt++) {
    const res = await fetch(url);
    if (res.ok) return await res.text();
    if (res.status < 500 && res.status !== 429) {
      throw new Error(`HTTP ${res.status}`);
    }
    await new Promise((r) => setTimeout(r, delayMs));
    delayMs *= 2;
  }
  throw new Error('exhausted retries');
}

export function useContent(key: string) {
  const [content, setContent] = useState<string>();
  const [error, setError] = useState('');
  const [tick, setTick] = useState(0);
  useEffect(() => {
    let active = true;
    fetch(`/api/content/${key}`)
      .then((r) => r.text())
      .then(
        (text) => active && setContent(text),
        (err: unknown) => active && setError(err instanceof Error ? err.message : String(err)),
      );
    return () => {
      active = false;
    };
  }, [key, tick]);
  return {
    content,
    error,
    retry: () => {
      setError('');
      setTick((t) => t + 1);
    },
  };
}

const REOPEN_MS = 30_000;

export function pullStream(onEvent: (data: string) => void) {
  let es: EventSource | undefined;
  let retry: ReturnType<typeof setTimeout> | undefined;
  function open() {
    retry = undefined;
    es = new EventSource('/api/events');
    es.onmessage = (m) => onEvent(m.data);
    es.onerror = () => {
      if (es?.readyState !== EventSource.CLOSED) return;
      es = undefined;
      retry = setTimeout(open, REOPEN_MS);
    };
  }
  open();
  return () => {
    if (retry) clearTimeout(retry);
    es?.close();
  };
}
