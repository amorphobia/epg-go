import assert from 'node:assert/strict'
import test from 'node:test'
import {beijingNow, clock, duration, makeSchedule, percent} from './assets/schedule.mjs'
import {broadcastTime, highlighted, searchDates, searchParams} from './assets/search.mjs'

test('search starts with all statuses in the same eight days as coverage', () => {
  const days = ['2026-12-26', '2026-12-27', '2026-12-28', '2026-12-29',
    '2026-12-30', '2026-12-31', '2027-01-01', '2027-01-02']
  const dates = searchDates(days)
  assert.equal(dates.get(''), '八天 · 12/26–01/02')
  assert.equal(dates.get('20261231'), '12/31 · 昨天')
  assert.equal(dates.get('20270101'), '01/01 · 今天')
  assert.equal(dates.get('20270102'), '01/02 · 明天')
  assert.equal([...dates.keys()].filter(k => k.length === 8).length, 38)
  assert.ok(dates.has('20261202') && dates.has('20270108'))
  const query = {q: ' 航拍 四川 ', dates: '', status: 'all'}
  assert.deepEqual(Object.fromEntries(searchParams(query)), {q: '航拍 四川'})
  assert.deepEqual(Object.fromEntries(searchParams({...query, status: 'past'})), {q: '航拍 四川', status: 'past'})
  assert.deepEqual(Object.fromEntries(searchParams({...query, ch: 'tv+', exact: true, dates: '20261231'})),
    {q: '航拍 四川', ch: 'tv+', exact: '1', from: '20261231', to: '20261231'})
  assert.equal(searchParams({...query, dates: '20270101:20270108'}).get('to'), '20270108')
})

test('search highlights literal words and locates midnight broadcasts in Beijing', () => {
  assert.deepEqual(highlighted('C++ [A] <&>', 'c++ [a]', false), ['', 'C++', ' ', '[A]', ' <&>'])
  assert.deepEqual(highlighted('航拍中国·四川', '四川 航拍', false), ['', '航拍', '中国·', '四川', ''])
  assert.deepEqual(broadcastTime({start: '2026-12-31T15:59:45Z', stop: '2026-12-31T16:00:00Z'}),
    {date: '2026-12-31', second: 86385, range: '23:59:45–24:00'})
  assert.equal(broadcastTime({start: '2027-01-01T00:00:00+08:00', stop: '2027-01-01T01:00:00+08:00'}).second, 0)
})

test('Beijing date changes at 16:00 UTC, irrespective of browser time zone', () => {
  const midnight = Date.parse('2026-12-31T16:00:00Z')
  assert.deepEqual(beijingNow(midnight - 1), {date: '2026-12-31', second: 86399})
  assert.deepEqual(beijingNow(midnight), {date: '2027-01-01', second: 0})
  assert.equal(clock(0), '00:00')
  assert.equal(clock(3723), '01:02:03')
  assert.equal(clock(86400), '24:00')
  assert.equal(duration(1), '1 秒')
  assert.equal(duration(3300), '55 分钟')
  assert.equal(duration(3301), '55 分钟 1 秒')
})

test('coverage percentages match the Go report, including ties and sub-minute programmes', () => {
  assert.equal(percent(0, 0), '0%')
  assert.equal(percent(0, 1), '<0.1%')
  assert.equal(percent(18, 1), '1.2%')
  assert.equal(percent(54, 1), '3.8%')
  assert.equal(percent(720, 1), '50%')
  assert.equal(percent(1439, 1), '99.9%')
  assert.equal(percent(1440, 1), '100%')
})

test('leading, interior and trailing gaps preserve seconds and do not count as programmes', () => {
  const schedule = makeSchedule({
    date: '2027-01-01', source: 'a', placeholder: false,
    programmes: [
      {start: '2026-12-31T16:00:01Z', stop: '2026-12-31T16:00:31Z', title: 'A', description: '详情'},
      {start: '2027-01-01T00:00:32+08:00', stop: '2027-01-01T00:01:02+08:00', title: 'B'}
    ]
  })
  assert.deepEqual(schedule.items.map(p => [p.kind, p.start, p.end]), [
    ['gap', 0, 1], ['show', 1, 31], ['gap', 31, 32], ['show', 32, 62], ['gap', 62, 86400]
  ])
  assert.equal(schedule.items[0].title, '节目缺口')
  assert.equal(schedule.items[1].description, '详情')
  assert.equal(schedule.count, 2)
  assert.equal(schedule.coverage, 1)
  assert.equal(schedule.source, 'a')
})

test('adjacent programmes end at next midnight without a spurious gap', () => {
  const schedule = makeSchedule({
    date: '2026-12-31', source: 'b', placeholder: false,
    programmes: [
      {start: '2026-12-31T00:00:00+08:00', stop: '2026-12-31T12:00:00+08:00', title: 'A'},
      {start: '2026-12-31T12:00:00+08:00', stop: '2027-01-01T00:00:00+08:00', title: 'B'}
    ]
  })
  assert.equal(schedule.items.length, 2)
  assert.equal(schedule.items[1].end, 86400)
  assert.equal(schedule.coverage, 1440)
})

test('hourly placeholders have zero real coverage and no additional gap', () => {
  const hour = h => new Date(Date.UTC(2026, 11, 31, 16 + h)).toISOString()
  const schedule = makeSchedule({
    date: '2027-01-01', source: '', placeholder: true,
    programmes: Array.from({length: 24}, (_, h) => ({
      start: hour(h), stop: hour(h + 1), title: '精彩节目'
    }))
  })
  assert.equal(schedule.items.length, 24)
  assert.ok(schedule.items.every(p => p.kind === 'place' && p.end - p.start === 3600))
  assert.equal(schedule.count, 0)
  assert.equal(schedule.coverage, 0)
})
