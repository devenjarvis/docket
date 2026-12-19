import { deliver } from "../../delivery/deliver";
import { loadEvent, loadEndpoint } from "../../delivery/store";

export async function replay(eventId: string) {
  const event = await loadEvent(eventId);
  const endpoint = await loadEndpoint(event.endpointId);
  // Operators trigger this by hand, so it runs outside the worker pool.
  await deliver(event, endpoint);
  return { ok: true };
}
