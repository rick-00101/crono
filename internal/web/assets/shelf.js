// slider adds arrow buttons to a sideways list. The returned function refreshes
// them after the contents change.
const slider = list => {
  const make = (dir, label) => {
    const b = document.createElement('button')
    b.type = 'button'; b.className = `arrow ${dir < 0 ? 'back' : 'ahead'}`
    b.setAttribute('aria-label', label)
    b.onclick = () => list.scrollBy({ left: dir * list.clientWidth * .8, behavior: matchMedia('(prefers-reduced-motion:reduce)').matches ? 'auto' : 'smooth' })
    list.parentNode.append(b)
    return b
  }
  const back = make(-1, 'Scroll back'), next = make(1, 'Scroll forward')
  let queued = false // measuring is slow, so do it once per frame at most
  const measure = () => {
    queued = false
    back.hidden = list.scrollLeft < 8
    next.hidden = list.scrollLeft + list.clientWidth > list.scrollWidth - 8
  }
  const refresh = () => { if (!queued) { queued = true; requestAnimationFrame(measure) } }
  list.addEventListener('scroll', refresh, { passive: true })
  addEventListener('resize', refresh)
  refresh()
  return refresh
}
