/** Puts a job back on its queue to run again later. */
export type Enqueue<T> = (job: T, opts: { delayMs: number }) => Promise<void>;

/**
 * Retries a failed job by re-enqueueing it with a delay, so no worker
 * waits in between. Returns false once the job is out of attempts.
 */
export async function retryLater<T>(enqueue: Enqueue<T>, job: T, attempt: number, maxAttempts = 5): Promise<boolean> {
  if (attempt >= maxAttempts) return false;
  const delayMs = 1000 * 2 ** (attempt - 1);
  await enqueue(job, { delayMs });
  return true;
}
