const daySeconds = 24 * 3600
const pad = n => String(n).padStart(2, '0')

// Keep the browser's local time zone out of broadcast dates.
export function beijingNow(now = Date.now()) {
  const t = new Date(Number(now) + 8 * 3600 * 1000)
  return {
    date: t.toISOString().slice(0, 10),
    second: t.getUTCHours() * 3600 + t.getUTCMinutes() * 60 + t.getUTCSeconds()
  }
}

export function clock(second) {
  const hm = pad(Math.floor(second / 3600)) + ':' + pad(Math.floor(second / 60) % 60)
  return second % 60 ? hm + ':' + pad(second % 60) : hm
}

export function duration(seconds) {
  const minutes = Math.floor(seconds / 60)
  const rest = seconds % 60
  if (!rest) return minutes + ' 分钟'
  return (minutes ? minutes + ' 分钟 ' : '') + rest + ' 秒'
}

// Match Go's fmt.Sprintf("%.1f") rounding to the nearest even digit at ties.
export function percent(minutes, count) {
  if (minutes === 0 && count > 0) return '<0.1%'
  const tenths = minutes * 1000 / 1440
  const floor = Math.floor(tenths)
  const rounded = tenths - floor === 0.5 && floor % 2 === 0 ? floor : Math.round(tenths)
  return rounded / 10 + '%'
}

// The API supplies sorted, disjoint intervals. Insert the gaps only for display.
export function makeSchedule(day) {
  const midnight = Date.parse(day.date + 'T00:00:00+08:00')
  const second = stamp => (Date.parse(stamp) - midnight) / 1000
  const items = []
  let cursor = 0
  let covered = 0
  let count = 0
  function gap(end) {
    if (cursor < end) {
      items.push({start: cursor, end, title: '节目缺口', description: '', kind: 'gap'})
    }
  }

  for (const p of day.programmes) {
    const start = Math.max(cursor, second(p.start))
    const end = Math.min(daySeconds, second(p.stop))
    if (!(start < end)) continue
    gap(start)
    items.push({
      start, end, title: p.title, description: p.description || '',
      kind: day.placeholder ? 'place' : 'show'
    })
    if (!day.placeholder) {
      covered += end - start
      count++
    }
    cursor = end
  }
  gap(daySeconds)
  return {items, coverage: Math.floor(covered / 60), count, source: day.source}
}
