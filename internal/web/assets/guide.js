;(() => {
  const $ = id => document.getElementById(id)
  // ALL: every part of each title here, including parts only other guides list
  const ALL = JSON.parse($('data').textContent)
  const steps = [...document.querySelectorAll('.step')], boxes = steps.map(li => li.querySelector('input'))
  const keys = steps.map(li => li.dataset.k)

  const set = (list, on) => setParts(list, on, ALL)

  const update = () => {
    const s = load(), seen = new Set(s.seen), parts = new Set(s.parts)
    const hide = $('hide').checked
    let done = 0, next = -1, head = null, live = false
    steps.forEach((li, i) => {
      const on = seen.has(keys[i].split('@')[0]) || parts.has(keys[i])
      boxes[i].checked = on
      if (on) done++
      else if (next < 0) next = i
      li.hidden = hide && on && !fresh.has(i)
      li.classList.toggle('next', i === next)
    })
    for (const li of $('road').children) {
      if (li.classList.contains('era')) { if (head) head.hidden = !live; head = li; live = false }
      else if (!li.hidden) live = true
    }
    if (head) head.hidden = !live
    $('big').textContent = done === steps.length ? 'All watched' : `${done} of ${steps.length}`
    $('jump').hidden = next < 0 || done === 0
    $('jump').onclick = () => { steps[next].scrollIntoView({ block: 'center' }); boxes[next].focus({ preventScroll: true }) }
  }

  const fresh = new Set(), toast = $('toast')
  let act = () => {}
  const say = (text, button, fn) => {
    toast.firstChild.textContent = text
    toast.lastChild.textContent = button
    act = fn
    toast.hidden = false
  }
  toast.lastChild.onclick = () => { toast.hidden = true; act(); update() }

  $('road').addEventListener('change', e => {
    const i = boxes.indexOf(e.target), on = e.target.checked
    toast.hidden = true
    set([keys[i]], on)
    if (on) {
      fresh.add(i)
      const before = keys.filter((_, j) => j < i && !boxes[j].checked)
      if (before.length) say(`${before.length} before this ${before.length === 1 ? "isn't" : "aren't"} ticked.`, 'Tick those too', () => {
        set(before, true)
        setTimeout(() => say(`Ticked ${before.length} more.`, 'Undo', () => set(before, false)))
      })
    }
    update()
  })
  $('hide').onchange = () => { fresh.clear(); update() }
  $('tools').hidden = false
  addEventListener('storage', update)
  addEventListener('pageshow', e => e.persisted && update())
  update()
})()
