// Streaming availability and the country and services picker in the top bar.
const placeName = c => { try { return new Intl.DisplayNames(['en'], { type: 'region' }).of(c) } catch { return c } }
const homeCountry = () => {
  // Many people in India browse in US English, so the time zone counts first.
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone
  return load().where?.country ||
    (/^Asia\/(Kolkata|Calcutta)$/.test(zone) ? 'IN' : new Intl.Locale(navigator.language).region) || 'US'
}

// showOffer fills the platform line on a card and reports whether it's covered by
// the person's own services.
const showOffer = (card, offer, mine, place) => {
  const el = card.querySelector('.on')
  if (!el) return false
  const s = offer?.s || [], r = offer?.r || [], have = s.filter(n => mine.has(n))
  const best = have[0] || s[0], more = s.length - 1
  el.textContent = best ? best + (more ? ` +${more}` : '') : r.length ? `Rent on ${r[0]}` : offer === null ? '' : 'Not listed'
  el.title = s.length ? `Streams on ${s.join(', ')}` : r.length ? `Rent or buy on ${r.join(', ')}` : offer === null ? '' : `No streaming info for ${place}`
  el.className = `on${have.length ? ' have' : best && !mine.size ? '' : ' weak'}`
  return have.length > 0
}

// whereToWatch loads offers for the chosen country and calls show with them, again
// after every change in the picker. ids decide which services are worth listing.
const whereToWatch = (ids, show) => {
  const box = document.getElementById('where')
  if (!box) return
  const country = box.querySelector('select'), chips = box.querySelector('.chips'), place = box.querySelector('b')
  let offers = {}
  const mine = () => new Set(load().where?.mine || [])
  const draw = () => {
    const my = mine(), count = {}
    for (const id of ids) for (const n of offers[id]?.s || []) count[n] = (count[n] || 0) + 1
    for (const n of my) count[n] ??= 0
    chips.replaceChildren(...Object.keys(count).sort((a, b) => my.has(b) - my.has(a) || count[b] - count[a]).slice(0, 14).map(n => {
      const l = document.createElement('label'), c = document.createElement('input'), s = document.createElement('span')
      c.type = 'checkbox'; c.name = 'svc'; c.value = n; c.checked = my.has(n); s.textContent = n
      l.append(c, s)
      return l
    }))
    show(offers, my, placeName(country.value))
  }
  const get = async () => {
    const c = country.value
    place.textContent = placeName(c)
    try {
      const r = await fetch(`/api/where?country=${c}`), got = r.ok && await r.json()
      if (!got || c !== country.value) return // changed again meanwhile
      offers = got
    } catch { return }
    box.hidden = false
    draw()
  }
  country.onchange = () => {
    save(s => { s.where = { country: country.value, mine: [] } }) // services differ by country
    get()
  }
  chips.onchange = e => {
    const m = mine(), n = e.target.value
    e.target.checked ? m.add(n) : m.delete(n)
    save(s => { s.where = { country: country.value, mine: [...m] } })
    draw()
    chips.querySelector(`[value="${CSS.escape(n)}"]`)?.focus()
  }
  addEventListener('click', e => { if (!box.contains(e.target)) box.open = false })
  box.addEventListener('keydown', e => { if (e.key === 'Escape') { box.open = false; box.firstElementChild.focus() } })
  const list = [...country.options]
  for (const o of list) o.textContent = placeName(o.value)
  country.replaceChildren(...list.sort((a, b) => a.text.localeCompare(b.text)))
  country.value = [homeCountry(), 'US', list[0].value].find(c => list.some(o => o.value === c))
  get()
}
