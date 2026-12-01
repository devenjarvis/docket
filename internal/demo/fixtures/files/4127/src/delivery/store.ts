import { db } from "../lib/db";

export async function markDelivered(id: string, attempts: number) {
  await db.query(
    "UPDATE webhook_events SET status = 'delivered', delivered_at = now(), attempts = $2 WHERE id = $1",
    [id, attempts],
  );
}

export async function markFailed(id: string, attempts: number) {
  await db.query(
    "UPDATE webhook_events SET status = 'failed', attempts = $2 WHERE id = $1",
    [id, attempts],
  );
}

export async function enqueue(id: string, endpointId: string, payload: unknown) {
  await db.query(
    "INSERT INTO webhook_events (id, endpoint_id, payload, status, attempts) VALUES ($1, $2, $3, 'pending', 0)",
    [id, endpointId, payload],
  );
}

/**
 * Claims the oldest pending event for a worker slot. The claim is a lease,
 * not a lock: once lease_until has passed, any slot can claim the row again.
 */
export async function claimNext(slot: number, leaseMs: number) {
  const { rows } = await db.query(
    `UPDATE webhook_events
        SET claimed_by = $1, lease_until = now() + $2 * interval '1 millisecond'
      WHERE id = (
        SELECT id FROM webhook_events
         WHERE status = 'pending' AND (lease_until IS NULL OR lease_until < now())
         ORDER BY created_at
         LIMIT 1
         FOR UPDATE SKIP LOCKED
      )
      RETURNING id, endpoint_id AS "endpointId", payload`,
    [slot, leaseMs],
  );
  return rows[0] ?? null;
}

export async function loadEvent(id: string) {
  const { rows } = await db.query("SELECT id, endpoint_id AS \"endpointId\", payload FROM webhook_events WHERE id = $1", [id]);
  return rows[0];
}

export async function loadEndpoint(id: string) {
  const { rows } = await db.query("SELECT id, url, secret FROM endpoints WHERE id = $1", [id]);
  return rows[0];
}
