export type ActivityGrouping = 'day' | 'week' | 'month';

export function readActivityGrouping(value: string | null): ActivityGrouping {
  return value === 'week' || value === 'month' ? value : 'day';
}

function bucketKey(date: string, grouping: Exclude<ActivityGrouping, 'day'>): string {
  if (grouping === 'month') return date.slice(0, 7);
  const monday = new Date(`${date}T00:00:00Z`);
  monday.setUTCDate(monday.getUTCDate() - ((monday.getUTCDay() + 6) % 7));
  return monday.toISOString().slice(0, 10);
}

export function activityBuckets<T extends { date: string }>(
  days: readonly T[],
  grouping: ActivityGrouping,
) {
  if (grouping === 'day')
    return days.map((day) => ({ from: day.date, to: day.date, label: day.date, days: [day] }));
  const groups = new Map<string, T[]>();
  for (const day of days) {
    const key = bucketKey(day.date, grouping);
    const group = groups.get(key);
    if (group === undefined) groups.set(key, [day]);
    else group.push(day);
  }
  return [...groups.values()].map((group) => {
    const from = group[0]!.date;
    const to = group.at(-1)!.date;
    return { from, to, label: from === to ? from : `${from} – ${to}`, days: group };
  });
}
