;(() => {
  const shelves = [...document.querySelectorAll('.shelf')].map(el => ({
    el, id: el.dataset.line, cards: [...el.querySelectorAll('[data-id]')], refresh: slider(el.querySelector('ul')),
  }))
  const cards = shelves.flatMap(s => s.cards)

  const show = first => {
    const seen = new Set(load().seen)
    for (const s of shelves) {
      let n = 0, next = null
      for (const c of s.cards) {
        const on = seen.has(c.dataset.id)
        c.classList.toggle('seen', on)
        if (on) { n++; next = null } else next ??= c // the first one after the latest seen
      }
      next ??= s.cards.find(c => !seen.has(c.dataset.id))
      for (const el of document.querySelectorAll(`[data-count="${s.id}"]`)) {
        el.dataset.base ??= el.textContent
        el.textContent = n ? `${n} of ${s.cards.length} seen` : el.dataset.base
      }
      // Start each shelf where the person left off.
      if (first && n && next) {
        const ul = next.parentNode, cover = ul.firstElementChild
        ul.scrollLeft = next.offsetLeft - (getComputedStyle(cover).position === 'sticky' ? cover.offsetWidth + 16 : 16)
      }
      s.refresh()
    }
  }
  crono.set = (id, on) => { setSeen([id], on); show() }
  crono.changed = () => show()
  show(true)
  addEventListener('storage', () => show())
  addEventListener('pageshow', e => e.persisted && show())

  whereToWatch(cards.map(c => c.dataset.id), (offers, mine, place) => {
    for (const c of cards) showOffer(c, 'soon' in c.dataset ? null : offers[c.dataset.id], mine, place)
  })

  const genres = document.getElementById('genres')
  const box = document.querySelector('#find input'), none = document.getElementById('none')
  const find = () => {
    const q = box.value.trim().toLowerCase()
    const genre = q ? '' : genres.querySelector(':checked').value // a search looks everywhere
    let any = false
    for (const s of shelves) {
      const all = s.el.dataset.name.toLowerCase().includes(q)
      let hit = false
      for (const c of s.cards) {
        c.hidden = !all && !c.querySelector('.t').textContent.toLowerCase().includes(q)
        hit ||= !c.hidden
      }
      s.el.hidden = !hit || genre && s.el.dataset.genre !== genre
      any ||= hit
      if (q) s.el.querySelector('ul').scrollLeft = 0
      s.refresh()
    }
    document.getElementById('gap').hidden = !!q || genre && genre !== 'Superheroes'
    genres.hidden = !!q
    none.hidden = any
  }
  box.value = new URLSearchParams(location.search).get('q') || ''
  box.addEventListener('input', find)
  genres.addEventListener('change', find)
  genres.hidden = false
  box.form.addEventListener('submit', e => { e.preventDefault(); find() })
  if (box.value) find()
})()
