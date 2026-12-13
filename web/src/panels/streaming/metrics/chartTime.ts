const clock = new Intl.DateTimeFormat(undefined, {
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});
const clockSeconds = new Intl.DateTimeFormat(undefined, {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hourCycle: "h23",
});

// Axis ticks show hh:mm, adding seconds only when the tick is not on a whole
// minute; the hover readout always shows seconds.
export function formatChartTime(ms: number, seconds = false): string {
  const date = new Date(ms);
  return seconds || date.getSeconds() !== 0
    ? clockSeconds.format(date)
    : clock.format(date);
}
