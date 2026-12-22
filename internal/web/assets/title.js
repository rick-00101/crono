// The side panel with everything about one title. Pages can replace these hooks to
// keep their own view in step.
const crono = {
  isSeen: id => load().seen.includes(id),
  set: (id, on) => setSeen([id], on),
  changed: () => {},
  fixed: false,
}
;(() => {
  const cache = new Map()
  const get = id => {
    const url = `/title/${id}?part&country=${homeCountry()}`
    if (!cache.has(url)) {
      cache.set(url, fetch(url).then(r => r.ok ? r.text() : Promise.reject()))
      cache.get(url).catch(() => cache.delete(url))
    }
    return cache.get(url)
  }

  // wire brings the contents of a title page to life, in the panel or on its own.
  const wire = root => {
    const art = root.querySelector('article'), id = art.dataset.id
    const all = art.dataset.parts ? art.dataset.parts.split(' ') : []
    const mark = art.querySelector('.mark'), boxes = [...art.querySelectorAll('.ep input')]
    for (const el of art.querySelectorAll('[data-country]')) el.textContent = placeName(el.dataset.country)
    const draw = () => {
      const on = crono.isSeen(id), parts = new Set(load().parts)
      if (mark) {
        mark.hidden = false
        mark.setAttribute('aria-pressed', on)
        mark.textContent = on ? 'Watched' : 'Mark as watched'
      }
      for (const b of boxes) { b.checked = on || !crono.fixed && parts.has(`${id}@${b.value}`); b.disabled = crono.fixed }
    }
    if (mark) mark.onclick = () => { crono.set(id, !crono.isSeen(id)); draw() }
    art.addEventListener('change', e => {
      if (!e.target.closest('.ep')) return
      setParts([`${id}@${e.target.value}`], e.target.checked, { [id]: all })
      crono.changed()
      draw()
    })
    draw()
  }

  const panel = document.createElement('dialog'), body = document.createElement('div'), close = document.createElement('button')
  panel.className = 'panel'
  close.className = 'close'; close.type = 'button'; close.textContent = 'Close'
  close.onclick = () => panel.close()
  panel.append(close, body)
  panel.addEventListener('click', e => { if (e.target === panel) panel.close() }) // the backdrop
  document.body.append(panel)

  let want = ''
  const open = async (id, href) => {
    want = id
    try {
      const html = await get(id)
      if (want !== id) return
      body.innerHTML = html // our own server's template
    } catch { location.href = href; return }
    wire(body)
    panel.setAttribute('aria-label', body.querySelector('h2').textContent)
    if (!panel.open) panel.showModal()
    panel.scrollTop = 0
  }
  const link = e => e.target.closest?.('a[href^="/title/"]')
  const idOf = a => a.pathname.split('/')[2]
  document.addEventListener('click', e => {
    const a = link(e)
    if (!a || e.ctrlKey || e.metaKey || e.shiftKey || e.button) return
    e.preventDefault()
    open(idOf(a), a.href)
  })
  // Start loading as soon as someone aims at a title.
  document.addEventListener('pointerover', e => { const a = link(e); if (a && e.pointerType === 'mouse') get(idOf(a)).catch(() => {}) })

  // On a title's own page, swap in the version that knows the visitor's country.
  const own = document.querySelector('main article[data-id]')
  if (own) {
    const root = own.parentNode
    wire(root)
    get(own.dataset.id).then(html => { root.innerHTML = html; wire(root) }).catch(() => {})
  }
})()
