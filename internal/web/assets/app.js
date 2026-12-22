;(() => {
  const $ = id => document.getElementById(id)
  const form = $('app'), road = $('road'), { titles: T, parts } = JSON.parse($('data').textContent)
  const line = location.pathname.slice(1), shared = 'shared' in form.dataset
  const rows = [], heads = []
  for (const li of road.children) li.dataset.era ? heads[li.dataset.era] = li : rows[li.dataset.i] = li
  const boxes = rows.map(li => li.querySelector('input'))
  const plural = (n, a, b) => n === 1 ? a : b

  let seen = new Set(shared ? boxes.filter(b => b.checked).map(b => b.value) : load().seen)
  let fresh = new Set() // ticked during this visit; kept on screen so rows don't vanish

  const pick = (name, v) => { const el = form.querySelector(`[name=${name}][value="${v}"]`); if (el) el.checked = true }
  const read = () => ({
    goal: form.goal.value, depth: form.depth.value, order: form.order.value,
    films: !!form.films?.checked, filler: !!form.filler?.checked, view: form.view.value,
    hours: Math.min(999, Math.max(0, Math.floor(+form.hours.value) || 0))
  })

  // A plain visit restores this line's last options. Options in the URL win.
  if (!location.search) {
    const o = load().f[line]
    if (o) {
      if (o.goal === '' || T.some(t => t.id === o.goal)) form.goal.value = o.goal
      pick('depth', o.depth); pick('order', o.order)
      if (form.films) form.films.checked = !!o.films
      if (form.filler) form.filler.checked = !!o.filler
      form.hours.value = o.hours || ''
    }
  }

  // duration in view.go formats the same way
  const duration = m => {
    const h = Math.floor(m / 60)
    return !h ? `${m} min` : m % 60 === 0 || h >= 100 ? `${h} h` : `${h} h ${m % 60} min`
  }

  let laid = '', shown = ''
  const layout = o => { // moving nodes drops focus, so only do it when the order changes
    const key = [o.order, o.view, o.goal].join()
    if (key === laid) return
    laid = key
    const idx = T.map((_, i) => i), goal = T.findIndex(t => t.id === o.goal)
    if (o.order === 'release') idx.sort((a, b) => T[a].d < T[b].d ? -1 : T[a].d > T[b].d ? 1 : a - b)
    if (o.order === 'first') idx.sort((a, b) => T[a].p - T[b].p)
    if (goal >= 0 && o.view === 'route') idx.push(...idx.splice(idx.indexOf(goal), 1))
    const placed = new Set(), frag = document.createDocumentFragment()
    for (const i of idx) {
      const e = T[i].e
      if (!placed.has(e) && !(i === goal && o.view === 'route')) { placed.add(e); frag.append(heads[e]) }
      frag.append(rows[i])
    }
    heads.forEach((h, e) => placed.has(e) || frag.append(h))
    road.append(frag)
  }

  const update = () => {
    const o = read(), st = plan(T, seen, o), all = o.view === 'all', live = new Set()
    let todo = 0, soon = 0, min = 0, skip = 0, cut = 0, miss = 0
    layout(o)
    T.forEach((t, i) => {
      const li = rows[i], s = st[i], goal = t.id === o.goal
      if (s === 'todo') { todo++; t.s ? soon++ : min += minutes(t, o) }
      if (s === 'skip') skip++
      if (s === 'cut') cut++
      if (s === 'todo' && li.classList.contains('miss')) miss++
      li.className = `stop ${s}${goal ? ' goal' : ''}${t.s ? ' soon' : ''}${li.classList.contains('miss') ? ' miss' : ''}`
      li.hidden = !(all || s === 'todo' || s === 'seen' && fresh.has(t.id))
      boxes[i].checked = seen.has(t.id)
      if (!li.hidden && !(goal && !all)) live.add(t.e)
    })
    heads.forEach((h, e) => { h.hidden = o.order !== 'story' || !live.has(e) })

    const [big, small] = [document.createElement('p'), document.createElement('p')]
    big.className = 'big'
    big.textContent = todo ? `${todo} to watch` : 'All caught up'
    small.textContent = [min && `About ${duration(min)}`, soon && `${soon} not out yet`].filter(Boolean).join(', plus ')
    $('sum').replaceChildren(big, small)
    if (miss) {
      const p = document.createElement('p')
      p.textContent = `${miss} ${plural(miss, "isn't", "aren't")} on your services`
      $('sum').append(p)
    }
    for (const el of form.querySelectorAll('[data-depth]')) {
      const s = plan(T, seen, { ...o, depth: el.dataset.depth, hours: 0 })
      el.textContent = `${Math.floor((T.reduce((a, t, i) => a + (s[i] === 'todo' && !t.s ? minutes(t, o) : 0), 0) + 30) / 60)} h`
    }
    $('cutnote').hidden = !cut
    $('cutnote').firstChild.textContent = `${cut} more left out to fit your time.`
    $('skipnote').hidden = !skip
    $('skipnote').firstChild.textContent =
      `${skip} earlier ${plural(skip, 'title is', 'titles are')} optional, since you've already seen what came after.`
    $('done').hidden = all || todo > 0
    $('done').textContent = !o.goal ? "You've seen everything here."
      : seen.has(o.goal) ? `You've already seen ${T.find(t => t.id === o.goal).t}. Pick another title to catch up for.`
      : "You're all caught up."
    $('depth').disabled = !o.goal
    partial()
    const key = [o.order, o.view, o.goal].join()
    if (key !== shown) { shown = key; road.scrollLeft = 0 }
    slide()
  }

  const persist = (ids, on) => {
    for (const id of ids) on ? seen.add(id) : seen.delete(id)
    if (!shared) setSeen(ids, on)
  }

  form.addEventListener('submit', e => e.preventDefault())
  form.addEventListener('change', e => {
    const el = e.target
    if (el.id === 'last' || el.id === 'hours') return
    if (el.name === 'seen') {
      persist([el.value], el.checked)
      if (el.checked) fresh.add(el.value)
    } else {
      fresh = new Set()
      keep()
    }
    update()
  })
  const keep = () => { if (!shared) save(s => { const { view, ...o } = read(); s.f[line] = o }) }
  form.hours.addEventListener('input', () => { keep(); update() })

  // "I've seen every film up to ..."
  const last = $('last'), toast = $('toast')
  T.map((t, i) => i).filter(i => !T[i].g && !T[i].s).sort((a, b) => T[a].d < T[b].d ? -1 : 1)
    .forEach(i => last.add(new Option(`${T[i].t} (${T[i].d.slice(0, 4)})`, i)))
  let undo = []
  $('mark').onclick = () => {
    if (last.value === '') return last.focus()
    undo = upTo(T, +last.value, 'tv' in $('upto').dataset).filter(id => !seen.has(id))
    persist(undo, true)
    toast.firstChild.textContent = undo.length
      ? `Ticked off ${undo.length} ${plural(undo.length, 'title', 'titles')}.` : 'Those were already ticked.'
    toast.lastChild.hidden = !undo.length
    toast.hidden = false
    update()
  }
  toast.lastChild.onclick = () => { persist(undo, false); toast.hidden = true; last.focus(); update() }
  $('upto').hidden = false

  for (const id of ['skipnote', 'cutnote']) {
    const more = document.createElement('button')
    more.type = 'button'
    more.textContent = 'Show them'
    more.onclick = () => { pick('view', 'all'); update(); form.querySelector('[name=view]:checked').focus() }
    $(id).append(' ', more)
  }

  // Titles partly watched through an episode guide
  const partial = () => {
    const n = {}
    if (!shared) for (const p of load().parts) { const id = p.split('@')[0]; n[id] = (n[id] || 0) + 1 }
    T.forEach((t, i) => {
      let el = rows[i].querySelector('.part')
      if (!el && n[t.id]) { el = document.createElement('p'); el.className = 'part'; rows[i].append(el) }
      if (el) { el.hidden = !n[t.id] || seen.has(t.id); el.textContent = `${n[t.id]} of ${parts[t.id]} ${t.k === 'series' ? 'episodes' : 'parts'} watched` }
    })
  }

  // Offers arrive after the page, so the route never waits for them.
  whereToWatch(T.map(t => t.id), (offers, mine, place) => {
    T.forEach((t, i) => {
      const have = showOffer(rows[i], t.s ? null : offers[t.id], mine, place)
      rows[i].classList.toggle('miss', mine.size > 0 && !have && !t.s)
    })
    update()
  })

  // The side panel ticks titles off through these.
  crono.isSeen = id => seen.has(id)
  crono.set = (id, on) => { persist([id], on); if (on) fresh.add(id); update() }
  crono.changed = () => sync()
  crono.fixed = shared // a shared route isn't yours to tick episodes in

  // Sharing puts everything in the URL; opening it never touches saved progress.
  const share = $('share')
  share.hidden = false
  share.onclick = async () => {
    const o = read(), q = new URLSearchParams({ goal: o.goal, depth: o.depth })
    q.set('order', o.order)
    if (o.films) q.set('films', '1')
    if (o.filler) q.set('filler', '1')
    if (o.hours) q.set('hours', o.hours)
    q.set('seen', T.filter(t => seen.has(t.id)).map(t => t.id).join('.'))
    const url = `${location.origin}/${line}?${q}`
    try {
      await navigator.clipboard.writeText(url)
      share.textContent = 'Link copied'
      setTimeout(() => share.textContent = 'Copy link to this route', 2000)
    } catch { prompt('Copy this link:', url) }
  }
  if (shared) {
    $('shared').hidden = false
    $('adopt').onclick = () => {
      save(s => {
        s.seen = [...new Set([...s.seen, ...seen])]
        const { view, ...o } = read()
        s.f[line] = o
      })
      location.href = '/' + line
    }
  }

  // Another tab, or this one coming back from the back button
  const sync = () => {
    if (shared) return
    const now = new Set(load().seen)
    for (const id of now) if (!seen.has(id)) fresh.add(id)
    seen = now
    update()
  }
  addEventListener('storage', sync)
  addEventListener('pageshow', e => { if (e.persisted) sync() })
  const slide = slider(road)
  update()
})()
