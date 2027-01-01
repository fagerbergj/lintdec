export type StepUsage = { input: number; output: number };

// Documents are strict JSON, so absent values are null rather than optional fields.
export type StepRecord = {
  name: string;
  status: 'pending' | 'done' | 'failed';
  startedAt: number | null;
  /** LLM calls made by this step; absent on records written before it existed. */
  turns?: number;
  /** Token totals across this step's LLM calls; absent on records written before it existed. */
  usage?: StepUsage;
  error: string | null;
};

/** A github review session's pull request, from its key github:<owner>/<repo>#<n>; undefined for any other key. */
export function prOf(sessionKey: string): { repo: string; owner: string; name: string; number: string } | undefined {
  const m = /^github:(([^/]+)\/([^#]+))#(\d+)$/.exec(sessionKey);
  return m ? { repo: m[1]!, owner: m[2]!, name: m[3]!, number: m[4]! } : undefined;
}

const DECISION_APIS = new Set(['systemone', 'openai-decisions']);

/** Canonical default protocol for a model lacking an explicit `api` on a provider: chat if supported, else first decision protocol. */
export function defaultProviderApi(apis: readonly string[] | undefined, fallback?: string): string {
  const list = apis?.length ? apis : fallback ? [fallback] : [];
  if (list.includes('openai-completions')) return 'openai-completions';
  return list.find((a) => DECISION_APIS.has(a)) ?? 'openai-completions';
}

export async function recordSource(env: { writeFile(path: string, data: string): Promise<void> }, path: string, text: string) {
  // Kept for read_source; a failed write is ignored so it loses only that text, not the fetch.
  await env.writeFile(path, text);
  return path;
}
