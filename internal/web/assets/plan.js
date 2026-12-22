// Mirrors internal/plan/plan.go. TestJSParity fails if the two ever disagree.
// T: [{id, d(ate), k(ind), g(uest), n(eeds), h(elps), m(inutes), ep(isodes), c(anon episodes)}], where n and h hold indexes into T.
const minutes = (t, o) => o.filler || !t.ep ? t.m : Math.floor(t.m * t.c / t.ep)
function plan(T, seen, o) {
  const goal = T.findIndex(t => t.id === o.goal), full = [], open = []
  const walk = (marks, i, stop) => {
    if (marks[i] || stop && seen.has(T[i].id)) return
    marks[i] = true
    T[i].n.forEach(j => walk(marks, j, stop))
  }
  if (goal >= 0) {
    const roots = o.depth === 'essential' ? [goal] : [goal, ...T[goal].h]
    for (const r of roots) {
      walk(full, r, false)
      if (!seen.has(T[goal].id)) walk(open, r, true)
    }
  }
  if (goal < 0 || o.depth === 'everything')
    T.forEach((t, i) => {
      if (!t.g && (goal < 0 || t.d <= T[goal].d)) full[i] = true
      open[i] = full[i]
    })
  const st = T.map((t, i) =>
    !full[i] || i !== goal && (o.films && t.k === 'series' || !o.filler && t.ep > 0 && t.c === 0) ? 'off'
      : seen.has(t.id) ? 'seen' : open[i] ? 'todo' : 'skip')
  if (o.hours > 0) fit(T, st, goal, o)
  return st
}

function fit(T, st, goal, o) {
  const visited = [], queue = [], keep = [], show = i => T[i].id.replace(/-s\d+$/, '')
  const near = root => {
    let at = queue.length
    if (!visited[root]) { visited[root] = true; queue.push(root) }
    for (; at < queue.length; at++)
      for (const j of T[queue[at]].n) if (!visited[j]) { visited[j] = true; queue.push(j) }
  }
  if (goal >= 0) {
    near(goal)
    if (o.depth !== 'essential') T[goal].h.forEach(near)
  }
  st.forEach((_, i) => visited[i] || queue.push(i))
  let left = o.hours * 60
  for (const i of queue) {
    if (st[i] !== 'todo' || keep[i]) continue
    const group = [i]
    let cost = minutes(T[i], o)
    for (let at = 0; at < group.length; at++)
      for (const j of T[group[at]].n)
        if (show(j) === show(group[at]) && st[j] === 'todo' && !keep[j]) { group.push(j); cost += minutes(T[j], o) }
    if (cost > left && i !== goal) continue
    left -= cost
    group.forEach(j => { keep[j] = true })
  }
  st.forEach((s, i) => { if (s === 'todo' && !keep[i]) st[i] = 'cut' })
}

// Mirrors plan.UpTo: how far someone got, by story in a TV franchise, by film otherwise.
function upTo(T, i, tv) {
  if (tv) {
    const got = new Set(), walk = j => { if (!got.has(j)) { got.add(j); T[j].n.forEach(walk) } }
    walk(i)
    return T.filter((_, j) => got.has(j)).map(t => t.id)
  }
  return T.filter((t, j) => j === i || !t.g && t.k === 'film' && t.d <= T[i].d).map(t => t.id)
}
