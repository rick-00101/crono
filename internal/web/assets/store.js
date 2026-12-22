// Everything saved in this browser, under one key:
//   seen   title IDs, across all franchises
//   parts  "title@part" for titles only partly watched
//   f      chosen options per franchise
//   where  {country, mine: [streaming services]}
const load = () => {
  let s
  try { s = JSON.parse(localStorage.crono) } catch {}
  const list = x => Array.isArray(x) ? x : []
  return { ...s, seen: list(s?.seen), parts: list(s?.parts), f: s?.f || {} }
}
const save = change => {
  const s = load()
  change(s)
  try { localStorage.crono = JSON.stringify(s) } catch {}
}
// setParts ticks "title@part" keys. A fully watched title is stored as seen, a
// partly watched one as its parts. all: {title: [every part it has]}
const setParts = (list, on, all) => save(s => {
  const seen = new Set(s.seen), parts = new Set(s.parts)
  for (const k of list) {
    const [t, p] = k.split('@')
    if (!p) { on ? seen.add(t) : seen.delete(t); continue }
    if (on) parts.add(k)
    else {
      if (seen.delete(t)) all[t].forEach(x => parts.add(`${t}@${x}`))
      parts.delete(k)
    }
  }
  for (const t in all) {
    const keys = all[t].map(x => `${t}@${x}`)
    if (keys.length && keys.every(k => parts.has(k))) seen.add(t)
    if (seen.has(t)) for (const k of [...parts]) if (k.startsWith(t + '@')) parts.delete(k) // filler too
  }
  s.seen = [...seen]
  s.parts = [...parts]
})
const setSeen = (ids, on) => save(s => {
  const all = new Set(s.seen)
  for (const id of ids) on ? all.add(id) : all.delete(id)
  s.seen = [...all]
  s.parts = s.parts.filter(p => !ids.includes(p.split('@')[0]))
})
// The search box needs JavaScript, so it only shows up with it.
document.getElementById('find')?.removeAttribute('hidden')
{ // bring the current universe into view in the library, without moving the page
  const nav = document.getElementById('library'), here = nav?.querySelector('[aria-current]')
  if (here) nav.scrollTop = here.offsetTop - nav.clientHeight / 2
}
