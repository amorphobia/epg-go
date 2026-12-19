import {beijingNow, makeSchedule, percent} from './schedule.mjs'
import {showDay, selectChannel, jumpToNow} from './timeline.mjs'

const table = document.querySelector('#coverage table')
const rows = Array.from(table.tBodies[0].rows)
const search = document.querySelector('.filters input')
const statusFilter = document.querySelector('.filters select')
const grid = document.querySelector('.grid')
const coverage = document.querySelector('#coverage')
const timeline = document.querySelector('#timeline')
const day = document.querySelector('#day')
const channel = document.querySelector('#channel')
const request = document.querySelector('#request')
const retry = document.querySelector('#retry')
const schedule = document.querySelector('#schedule')
const views = document.querySelector('.views')
const today = day.value
const group = document.querySelector('#groups select')
const selectedGroup = group?.value

group?.addEventListener('change', () => {
  const url = new URL(location.href)
  if (group.value) url.searchParams.set('group', group.value)
  else url.searchParams.delete('group')
  location.assign(url)
})
// A cached page can restore the last input value from before navigation.
window.addEventListener('pageshow', () => {
  if (group) group.value = selectedGroup
})

function filter() {
  const text = search.value.trim().toLowerCase()
  const status = statusFilter.value
  let total = 0
  for (const row of rows) {
    const matches = status === 'all' || (status === 'full'
      ? !row.querySelector('.partial, .empty')
      : row.querySelector('.' + status))
    row.hidden = !matches || !row.cells[0].textContent.toLowerCase().includes(text)
    if (!row.hidden) total++
  }
  document.querySelector('#none').hidden = total > 0
  document.querySelector('#total').textContent = total
}

function cell(row) {
  return row.cells[day.selectedIndex + 1].querySelector('button')
}

// A refresh may have completed since the HTML was rendered. Keep the current
// column in sync with the snapshot shown on the timeline.
function updateColumn(channels) {
  for (const row of rows) {
    const {coverage, count, source} = channels.get(row.dataset.channel)
    const button = cell(row)
    const title = count
      ? '来源 ' + source + ' · ' + count + ' 个节目 · 覆盖' + (coverage ? ' ' + coverage : '不足 1') + ' 分钟'
      : '无真实节目，全天使用占位节目'
    if (button.title !== title) {
      document.querySelector('.updated').hidden = true
      document.querySelector('#refresh').hidden = false
    }
    button.className = !count ? 'empty' : coverage === 1440 ? 'full' : 'partial'
    button.textContent = percent(coverage, count)
    button.title = title
  }
}

function revealCell() {
  filter()
  const row = rows.find(row => row.dataset.channel === channel.value)
  if (!row) return
  if (row.hidden) {
    search.value = ''
    statusFilter.value = 'all'
    filter()
  }
  table.querySelector('[aria-current]')?.removeAttribute('aria-current')
  const target = cell(row)
  target.setAttribute('aria-current', 'true')
  const bounds = target.getBoundingClientRect()
  const viewport = grid.getBoundingClientRect()
  const sticky = row.cells[0].getBoundingClientRect()
  if (bounds.left < sticky.right || bounds.right > viewport.right) {
    grid.scrollLeft += bounds.left - (viewport.right + sticky.right - bounds.width) / 2
  }
  target.scrollIntoView({block: 'nearest', inline: 'nearest'})
  target.focus({preventScroll: true})
}

let pending
let locateGap = false

async function loadDay() {
  pending?.abort()
  const controller = new AbortController()
  pending = controller
  const date = day.value
  schedule.hidden = true
  request.hidden = false
  retry.hidden = true
  request.querySelector('span').textContent = '正在读取节目单…'
  const timer = setTimeout(() => controller.abort(), 15000)
  try {
    const params = new URLSearchParams({date})
    if (selectedGroup) params.set('group', selectedGroup)
    const response = await fetch('/epg.json?' + params, {signal: controller.signal, cache: 'no-store'})
    if (!response.ok) throw new Error('HTTP ' + response.status)
    const data = await response.json()
    if (controller !== pending) return
    const channels = new Map()
    for (const {id, name, days} of data.channels) {
      if (days[0]?.date !== date) throw new Error('Unexpected programme date')
      channels.set(id, {id, name, ...makeSchedule(days[0])})
    }
    if (rows.some(row => !channels.has(row.dataset.channel))) throw new Error('Channel configuration changed')
    updateColumn(channels)
    request.hidden = true
    schedule.hidden = false
    showDay(channels, date, channel.value, locateGap)
    locateGap = false
  } catch (error) {
    if (controller !== pending) return
    console.error('读取节目单失败', error)
    schedule.hidden = true
    request.hidden = false
    request.querySelector('span').textContent = '无法读取当天的节目单，请重试或刷新页面。'
    retry.hidden = false
  } finally {
    clearTimeout(timer)
    if (pending === controller) pending = null
  }
}

function setView(inTimeline) {
  coverage.hidden = inTimeline
  timeline.hidden = !inTimeline
  for (const button of views.querySelectorAll('button')) {
    button.setAttribute('aria-pressed', button.getAttribute('aria-controls') === (inTimeline ? 'timeline' : 'coverage'))
  }
  const heading = inTimeline ? '节目时间轴' : '节目单覆盖率'
  document.querySelector('h1').textContent = heading
  document.title = heading + ' · EPG Go'
  if (inTimeline) {
    loadDay()
  } else {
    pending?.abort()
    pending = null
    revealCell()
  }
}

function navigate(inTimeline) {
  if (coverage.hidden === inTimeline) return
  history.pushState(null, '', inTimeline ? '#timeline' : location.pathname + location.search)
  setView(inTimeline)
}

table.addEventListener('click', event => {
  const button = event.target.closest('td button')
  if (!button) return
  channel.value = button.closest('tr').dataset.channel
  day.selectedIndex = button.parentElement.cellIndex - 1
  locateGap = true
  navigate(true)
})
views.addEventListener('click', event => {
  const button = event.target.closest('button')
  if (!button) return
  locateGap = false
  navigate(button.getAttribute('aria-controls') === 'timeline')
})
window.addEventListener('popstate', () => setView(location.hash === '#timeline'))
search.addEventListener('input', filter)
statusFilter.addEventListener('change', filter)
day.addEventListener('change', () => {
  locateGap = false
  loadDay()
})
channel.addEventListener('change', () => {
  if (!schedule.hidden) selectChannel(channel.value)
})
retry.addEventListener('click', loadDay)
document.querySelector('.ep-jump').addEventListener('click', () => {
  const change = day.value !== today || schedule.hidden
  day.value = today
  locateGap = false
  jumpToNow()
  if (change) loadDay()
})

document.querySelector('.filters').hidden = false
document.querySelector('#hint').hidden = false
views.hidden = false
grid.scrollLeft = grid.scrollWidth
if (location.hash === '#timeline') setView(true)

// The coverage table and its eight date options are rendered by the server.
const openedOn = beijingNow().date
setInterval(() => {
  if (!document.hidden && beijingNow().date !== openedOn) location.reload()
}, 30000)
