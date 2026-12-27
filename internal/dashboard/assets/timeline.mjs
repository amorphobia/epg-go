import {beijingNow, clock, duration, percent} from './schedule.mjs'

const panel = document.querySelector('#timeline')
const find = selector => panel.querySelector(selector)
const board = find('.ep-board')
const mobile = find('.ep-mob')
const dayEnd = 86400
let channels, date, channel, selected
let span = 3 * 3600
let now = beijingNow()
let from
let nextChange = 0

// Positions use seconds since Beijing midnight, including the right edge 24:00.
const clamp = (n, lo, hi) => Math.max(lo, Math.min(n, hi))
const overlaps = p => p.end > from && p.start < from + span
const range = p => clock(p.start) + '–' + clock(p.end)
const visibleNow = () => date === now.date && now.second >= from && now.second < from + span
const focalTime = () => visibleNow() ? now.second : from + span / 2
const at = second => channel.items.find(p => p.start <= second && second < p.end)

function center(second) {
  const start = Math.round((second - span / 2) / 1800) * 1800
  return Math.max(0, Math.min(start, dayEnd - span))
}

export function showDay(data, day, id, locateGap, focusSecond) {
  now = beijingNow()
  if (from === undefined) from = center(now.second)
  const resume = !locateGap && date === day && channel?.id === id && overlaps(selected)
  channels = data
  channel = channels.get(id)
  date = day
  const gap = locateGap && channel.items.find(p => p.kind === 'gap')
  if (gap) from = center((gap.start + gap.end) / 2)
  if (focusSecond !== undefined) {
    selected = at(focusSecond)
    from = center((selected.start + selected.end) / 2)
  } else {
    selected = gap || at(resume ? Math.max(from, selected.start) : focalTime())
  }
  render(true)
}

export function selectChannel(id) {
  channel = channels.get(id)
  selected = at(focalTime())
  render(true)
}

export function jumpToNow() {
  now = beijingNow()
  from = center(now.second)
  if (channel && date === now.date && !find('#schedule').hidden) {
    selected = at(now.second)
    render(true)
  }
}

function status(p) {
  if (p.kind !== 'show') return p.kind
  if (date < now.date || (date === now.date && p.end <= now.second)) return 'past'
  if (date === now.date && p.start <= now.second) return 'on'
  return 'next'
}

const labels = {gap: '未收录', place: '占位', past: '已播出', on: '正在播出', next: '待播出'}

// All titles, channel names and descriptions from feeds are plain text.
function element(tag, className, text) {
  const node = document.createElement(tag)
  if (className) node.className = className
  if (text !== undefined) node.textContent = text
  return node
}

function channelLabel(c) {
  const label = element('div', 'ep-ch')
  label.title = c.name === c.id ? c.id : c.name + ' · ' + c.id
  const pct = element('span', 'ep-pct')
  const meter = element('i', c.coverage < 1440 ? 'ep-notfull' : '')
  const fill = element('b')
  fill.style.width = c.coverage / 14.4 + '%'
  meter.append(fill)
  pct.append(meter, percent(c.coverage, c.count))
  label.append(element('strong', '', c.name), pct)
  return label
}

function position(node, value) {
  node.style.left = value + '%'
  return node
}

function rulerTicks(ruler, width, divisions) {
  const current = 100 * (now.second - from) / span
  const marker = clamp(current, 2600 / width, 100 - 2600 / width)
  for (let i = 0; i <= divisions; i++) {
    const x = 100 * i / divisions
    const time = element('span', 'ep-time', clock(from + i * span / divisions))
    if (i === divisions) time.classList.add('is-end')
    const offset = i === 0 ? 16 : i === divisions ? -16 : 0
    time.hidden = visibleNow() && Math.abs((x - marker) * width / 100 + offset) < 49
    ruler.append(position(time, x))
  }
  if (visibleNow()) {
    ruler.append(position(element('div', 'ep-balloon', clock(now.second - now.second % 60)), marker))
  }
}

function programmeButton(c, p, isMobile) {
  if (date === now.date && p.kind === 'show') {
    if (p.start > now.second) nextChange = Math.min(nextChange, p.start)
    if (p.end > now.second) nextChange = Math.min(nextChange, p.end)
  }
  const button = element('button', (isMobile ? 'ep-mobile-item' : 'ep-piece') + ' is-' + status(p))
  button.dataset.channel = c.id
  button.dataset.start = p.start
  button.type = 'button'
  button.title = [c.name, p.title, range(p), labels[status(p)]].join(' · ')
  button.setAttribute('aria-label', button.title)
  button.setAttribute('aria-pressed', p === selected)
  button.addEventListener('click', () => {
    channel = c
    selected = p
    find('#channel').value = c.id
    find('.ep-stage [aria-pressed=true]')?.setAttribute('aria-pressed', 'false')
    button.setAttribute('aria-pressed', 'true')
    board.querySelector('.is-focus')?.classList.remove('is-focus')
    button.closest('.ep-channelrow')?.querySelector('.ep-ch').classList.add('is-focus')
    detail()
  })
  return button
}

function desktop() {
  const header = element('div', 'ep-row ep-headerrow')
  const ruler = element('div', 'ep-ruler')
  header.append(element('span', '', '频道 / 当日覆盖'), ruler)
  const scroll = board.scrollTop
  board.replaceChildren(header)
  const width = ruler.clientWidth
  const divisions = span === 3600 ? 4 : width < 530 ? 3 : 6
  rulerTicks(ruler, width, divisions)

  const rows = document.createDocumentFragment()
  for (const c of channels.values()) {
    const row = element('div', 'ep-row ep-channelrow')
    const label = channelLabel(c)
    if (c === channel) label.classList.add('is-focus')
    const track = element('div', 'ep-track')
    for (let i = 0; i < divisions; i++) {
      track.append(position(element('i', 'ep-tick'), 100 * i / divisions))
    }
    for (const p of c.items.filter(overlaps)) {
      const left = Math.max(0, p.start - from)
      const right = Math.min(span, p.end - from)
      const pixels = (right - left) * width / span
      const button = programmeButton(c, p, false)
      // Keep short intervals selectable while preserving their actual position.
      const gap = pixels > 8 ? 3 : 0
      button.style.left = 'calc(' + left * 100 / span + '% + ' + gap / 2 + 'px)'
      button.style.width = 'calc(' + (right - left) * 100 / span + '% - ' + gap + 'px)'
      if (pixels < 108) button.classList.add(pixels < 32 ? 'is-tiny' : pixels < 68 ? 'is-narrow' : 'is-short')
      const title = pixels < 32 ? '···' : p.kind === 'gap' && pixels < 105 ? '缺口' : p.title
      button.append(element('span', '', title), element('small', '', pixels < 130 ? clock(p.start) : range(p)))
      track.append(button)
    }
    row.append(label, track)
    rows.append(row)
  }
  board.append(rows)
  if (visibleNow()) {
    for (const lane of board.querySelectorAll('.ep-ruler, .ep-track')) {
      lane.append(position(element('div', 'ep-redline'), (now.second - from) * 100 / span))
    }
  }
  board.scrollTop = scroll
}

function vertical() {
  const entries = channel.items.filter(overlaps).map(p => {
    const button = programmeButton(channel, p, true)
    const info = element('span')
    info.append(element('strong', '', p.title), element('small', '', labels[status(p)] + ' · ' + duration(p.end - p.start)))
    button.append(element('span', '', clock(p.start)), element('i', 'ep-dot'), info)
    return button
  })
  mobile.replaceChildren(...entries)
}

function detail() {
  const p = selected
  const state = status(p)
  find('#title').textContent = p.title
  find('#same-title').hidden = p.kind !== 'show' || Array.from(p.title).length > 512
  const tag = find('.ep-tag')
  tag.textContent = labels[state]
  tag.className = 'ep-tag is-' + state
  find('.ep-symbol').className = 'ep-symbol is-' + state
  const facts = [channel.name, range(p), duration(p.end - p.start)]
  if (channel.source) facts.push('来源 ' + channel.source)
  if (p.kind !== 'show') facts.push('不计入覆盖率')
  find('.ep-facts').replaceChildren(...facts.map(value => element('span', '', value)))
  find('.ep-desc').textContent = p.description
  find('.ep-desc').hidden = !p.description
  find('.ep-summary').textContent = channel.name + ' · ' + date + ' · ' + channel.count + ' 个节目 · 覆盖 ' +
    (channel.coverage === 0 && channel.count ? '不足 1' : channel.coverage) + ' 分钟'
  find('[data-step="-1"]').disabled = p.start === 0
  find('[data-step="1"]').disabled = p.end === dayEnd
}

function render(reveal = false) {
  now = beijingNow()
  nextChange = (Math.floor(now.second / 60) + 1) * 60
  const onMobile = board.clientWidth === 0
  const active = document.activeElement
  const keepFocus = find('.ep-stage').contains(active)
  if (onMobile) {
    board.replaceChildren()
    vertical()
  } else {
    mobile.replaceChildren()
    desktop()
  }
  find('.ep-range').textContent = clock(from) + ' – ' + clock(from + span)
  find('[data-shift="-1"]').disabled = from === 0
  find('[data-shift="1"]').disabled = from + span === dayEnd
  for (const b of panel.querySelectorAll('[data-hours]')) {
    b.setAttribute('aria-pressed', Number(b.dataset.hours) * 3600 === span)
  }
  detail()
  const selectedButton = find('.ep-stage [aria-pressed=true]')
  if (keepFocus) {
    const previous = Array.from(panel.querySelectorAll('[data-start]')).find(button =>
      button.dataset.channel === active.dataset.channel && button.dataset.start === active.dataset.start)
    const target = previous || selectedButton
    target.focus({preventScroll: true})
  }
  if (reveal) selectedButton.scrollIntoView({block: 'nearest', inline: 'nearest'})
}

panel.addEventListener('click', event => {
  const button = event.target.closest('[data-shift], [data-hours], [data-step]')
  if (!button || find('#schedule').hidden) return
  const {shift, hours, step} = button.dataset
  if (shift) {
    from = clamp(from + Number(shift) * span, 0, dayEnd - span)
    selected = at(focalTime())
  } else if (hours) {
    const middle = (Math.max(selected.start, from) + Math.min(selected.end, from + span)) / 2
    span = Number(hours) * 3600
    from = center(middle)
  } else {
    selected = channel.items[channel.items.indexOf(selected) + Number(step)]
    if (!overlaps(selected)) from = center((selected.start + selected.end) / 2)
  }
  render(true)
})

function active() {
  return channels && !panel.hidden && !find('#schedule').hidden && !document.hidden
}

let width = panel.clientWidth
new ResizeObserver(() => {
  if (active() && width !== panel.clientWidth) {
    width = panel.clientWidth
    render(true)
  }
}).observe(panel)

function tick() {
  if (!active()) return
  const current = beijingNow()
  if (current.date !== now.date || current.second >= nextChange || current.second < now.second) render()
}
document.addEventListener('visibilitychange', tick)
setInterval(tick, 1000)
