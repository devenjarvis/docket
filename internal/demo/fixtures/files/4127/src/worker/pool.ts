import { deliver } from "../delivery/deliver";
import { claimNext, loadEndpoint } from "../delivery/store";

const SLOTS = 8;
const LEASE_MS = 60_000;

/** Eight workers, one event each. A worker holds its slot until deliver() returns. */
export function startPool() {
  for (let i = 0; i < SLOTS; i++) void loop(i);
}

async function loop(slot: number) {
  for (;;) {
    const event = await claimNext(slot, LEASE_MS);
    if (!event) {
      await idle(1000);
      continue;
    }
    const endpoint = await loadEndpoint(event.endpointId);
    await deliver(event, endpoint);
  }
}

function idle(ms: number) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}
