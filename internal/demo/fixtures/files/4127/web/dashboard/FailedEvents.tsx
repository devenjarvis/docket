import { useFailedEvents } from "./api";
/** The events the delivery worker gave up on, newest first. */
export function FailedEvents() {
  const events = useFailedEvents();
  return (
    <table className="failed-events">
      {events.map((e) => (
        <tr key={e.id}>
          <td>{e.id}</td>
          <td>{e.attempts} attempts</td>
        </tr>
      ))}
    </table>
  );
}
