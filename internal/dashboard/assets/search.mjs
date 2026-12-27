import {beijingNow, clock} from './schedule.mjs'

const md = date => date.slice(5).replace('-', '/')
const compact = date => date.replaceAll('-', '')
const dayMS = 86400000

// The first option follows the coverage dates, including days with no data.
export function searchDates(days) {
  const today = days.at(-2)
  const dates = new Map([['', '八天 · ' + md(days[0]) + '–' + md(days.at(-1))]])
  const local = delta => new Date(Date.parse(today) + delta * dayMS).toISOString().slice(0, 10)
  function add(delta) {
    const d = local(delta)
    const label = ({0: '今天', 1: '明天', '-1': '昨天'})[delta] || '周' + '日一二三四五六'[new Date(d).getUTCDay()]
    dates.set(compact(d), md(d) + ' · ' + label)
  }
  for (let i = 1; i >= 2 - days.length; i--) add(i)
  dates.set(compact(local(-30)) + ':' + compact(local(-1)), '过去 30 天')
  dates.set(compact(today) + ':' + compact(local(7)), '今天至未来第 7 天')
  for (let i = 2; i <= 7; i++) add(i)
  for (let i = 1 - days.length; i >= -30; i--) add(i)
  return dates
}

export function searchParams({q, dates, status, ch, exact}) {
  const params = new URLSearchParams()
  if (q.trim()) params.set('q', q.trim())
  if (dates) {
    const [from, to = from] = dates.split(':')
    params.set('from', from)
    params.set('to', to)
  }
  if (status !== 'all') params.set('status', status)
  if (ch) params.set('ch', ch)
  if (exact) params.set('exact', '1')
  return params
}

// Match literal terms. Feed text must never be interpreted as HTML.
export function highlighted(title, q, exact) {
  if (exact) return [title]
  const terms = q.trim().split(/\s+/).filter(Boolean).sort((a, b) => b.length - a.length)
  if (!terms.length) return [title]
  const pattern = terms.map(term => term.replace(/[.*+?^$()|[\]{}\\]/g, '\\$&')).join('|')
  return title.split(new RegExp('(' + pattern + ')', 'iu'))
}

export function broadcastTime(item) {
  const {date, second} = beijingNow(Date.parse(item.start))
  const stop = beijingNow(Date.parse(item.stop))
  return {date, second, range: clock(second) + '–' + clock(stop.date === date ? stop.second : 86400)}
}

function updateState(node, start, stop, now) {
  node.classList.toggle('live', start <= now && now < stop)
  if (stop <= now) node.textContent = '已播出'
  else if (start > now) {
    const minutes = Math.ceil((start - now) / 60000)
    node.textContent = minutes <= 60 ? minutes + ' 分钟后' : '待播出'
  } else {
    const progress = document.createElement('progress')
    progress.max = stop - start
    progress.value = now - start
    progress.setAttribute('aria-label', '播出进度')
    node.replaceChildren('正在播 · 剩 ' + Math.ceil((stop - now) / 60000) + ' 分钟', progress)
  }
}

export function createSearch(days, channels, group, onSelect) {
  const panel = document.querySelector('#search')
  const form = panel.querySelector('form')
  const {q, dates, ch, exact} = form.elements
  const filters = Array.from(form.querySelectorAll('[data-status]'))
  const count = panel.querySelector('#search-count')
  const matches = panel.querySelector('#matches')
  const list = panel.querySelector('#search-list')
  const notice = panel.querySelector('#search-notice')
  const more = panel.querySelector('#search-more')
  const template = panel.querySelector('#search-hit')
  const options = searchDates(days)
  dates.replaceChildren(...Array.from(options, ([value, text]) => new Option(text, value)))
  for (const option of channels) ch.add(option.cloneNode(true))
  ch.selectedIndex = 0
  let status = 'all'
  let cursor, pending, timer, selected, scroll = 0
  let loaded, hash = '#search'

  function params() {
    return searchParams({q: q.value, dates: dates.value, status, ch: ch.value, exact: exact.checked})
  }

  function row(item, query, now) {
    const button = template.content.firstElementChild.cloneNode(true)
    const {date, second, range} = broadcastTime(item)
    button.querySelector('.hit-when strong').textContent = range
    button.querySelector('.hit-when span').textContent = options.get(compact(date)) || date
    const name = button.querySelector('.hit-programme strong')
    const full = query.has('exact')
    highlighted(item.title, query.get('q'), full).forEach((part, i) => {
      if (!part) return
      if (full || i % 2) {
        const mark = document.createElement('mark')
        mark.textContent = part
        name.append(mark)
      } else name.append(part)
    })
    button.querySelector('.hit-programme span').textContent = item.channels.map(c => c.name).join(' / ')
    const state = button.querySelector('.hit-state')
    state.dataset.start = Date.parse(item.start)
    state.dataset.stop = Date.parse(item.stop)
    updateState(state, Number(state.dataset.start), Number(state.dataset.stop), now)
    button.addEventListener('click', () => {
      selected = button
      onSelect({date, second, id: item.channels[0].id})
    })
    return button
  }

  function tick() {
    if (panel.hidden || document.hidden) return
    const now = Date.now()
    for (const state of list.querySelectorAll('.hit-state')) {
      if (state.textContent !== '已播出') updateState(state, Number(state.dataset.start), Number(state.dataset.stop), now)
    }
  }
  setInterval(tick, 30000)
  document.addEventListener('visibilitychange', tick)

  function cancel() {
    clearTimeout(timer)
    pending?.abort()
    pending = null
  }

  async function load() {
    cancel()
    const query = params()
    if (!query.has('q')) return
    if (group) query.set('group', group)
    if (cursor) query.set('cursor', cursor)
    const controller = new AbortController()
    pending = controller
    const timeout = setTimeout(() => controller.abort(), 15000)
    notice.textContent = '正在搜索…'
    more.hidden = true
    try {
      const response = await fetch('/api/search?' + query, {signal: controller.signal, cache: 'no-store'})
      if (!response.ok) {
        if (response.status === 400 && cursor && pending === controller) {
          reset()
          return
        }
        throw new Error('HTTP ' + response.status)
      }
      const page = await response.json()
      if (pending !== controller) return
      const now = Date.now()
      const buttons = page.items.map(item => row(item, query, now))
      list.append(...buttons)
      loaded = hash
      cursor = page.next_cursor
      const total = list.childElementCount
      count.textContent = cursor ? '已显示 ' + total + ' 场' : '共 ' + total + ' 场'
      notice.textContent = total ? '' : '没有找到匹配的节目，试试其他关键词、日期或频道。'
      more.hidden = !cursor
      more.textContent = '加载更多'
    } catch (error) {
      if (pending !== controller) return
      notice.textContent = '暂时无法读取搜索结果，请重试。'
      more.textContent = '重试'
      more.hidden = false
    } finally {
      clearTimeout(timeout)
      if (pending === controller) pending = null
    }
  }

  function reset(delay = 0) {
    cancel()
    loaded = cursor = selected = null
    list.replaceChildren()
    matches.scrollTop = 0
    count.textContent = ''
    more.hidden = true
    for (const b of filters) b.setAttribute('aria-pressed', b.dataset.status === status)
    const query = params().toString()
    hash = '#search' + (query ? '?' + query : '')
    if (location.hash !== hash) history.replaceState(null, '', hash)
    const max = exact.checked ? 512 : 64
    if (!q.value.trim()) notice.textContent = '输入节目名，查找已播、正在播和待播的场次。'
    else if (Array.from(q.value.trim()).length > max) notice.textContent = '关键词请限制在 ' + max + ' 个字符以内。'
    else {
      notice.textContent = '正在搜索…'
      timer = setTimeout(load, delay)
    }
  }

  form.addEventListener('submit', event => { event.preventDefault(); reset() })
  q.addEventListener('input', event => { if (!event.isComposing) reset(300) })
  q.addEventListener('compositionend', () => reset(300))
  for (const input of [dates, ch, exact]) input.addEventListener('change', () => reset())
  for (const b of filters) b.addEventListener('click', () => { status = b.dataset.status; reset() })
  more.addEventListener('click', load)

  return {
    get hash() { return hash },
    leave() {
      cancel()
      scroll = matches.scrollTop
      if (cursor) {
        more.hidden = false
        notice.textContent = ''
      }
    },
    open() {
      if (loaded === location.hash) {
        matches.scrollTop = scroll
        selected?.focus({preventScroll: true})
        tick()
        return
      }
      const query = new URLSearchParams(location.hash.split('?')[1])
      q.value = query.get('q') || ''
      const from = query.get('from'), to = query.get('to')
      dates.value = from === to ? from || '' : from + ':' + to
      if (dates.selectedIndex < 0) dates.selectedIndex = 0
      ch.value = query.get('ch') || ''
      if (ch.selectedIndex < 0) ch.selectedIndex = 0
      exact.checked = query.get('exact') === '1'
      status = filters.some(b => b.dataset.status === query.get('status')) ? query.get('status') : 'all'
      reset()
      if (!q.value) q.focus({preventScroll: true})
    }
  }
}
