import { createShapeId } from 'tldraw'

const COUNTER_ID = createShapeId('demo-counter-1')
const TIMER_ID = createShapeId('demo-timer-1')

export default function ({ editor, helpers, signal }) {
  // create the demo shapes if missing (idempotent)
  helpers.createShapesIfMissing([
    {
      id: COUNTER_ID,
      type: 'demo-counter',
      x: 100,
      y: 100,
      props: { count: 0, label: 'clicks', w: 220, h: 120 },
    },
    {
      id: TIMER_ID,
      type: 'demo-timer',
      x: 360,
      y: 100,
      props: { startedAt: 0, running: 0, label: 'chrono', w: 220, h: 120 },
    },
  ])

  // title note (stock shape, always works)
  helpers.createShapeIfMissing({
    id: createShapeId('demo-title'),
    type: 'note',
    x: 100,
    y: 20,
    props: { color: 'yellow', align: 'middle', fontSizeAdjustment: null, textLastEditedBy: null, richText: { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text: 'démo interactive — clique le compteur !' }] }] } },
  })

  // live timer: ephemeral rendering, never marks the file unsaved
  const timerShape = () => editor.getShape(TIMER_ID)
  let raf = null
  const tick = () => {
    const s = timerShape()
    if (s && s.props.running) {
      const elapsed = Math.floor((Date.now() - s.props.startedAt) / 1000)
      const mm = String(Math.floor(elapsed / 60)).padStart(2, '0')
      const ss = String(elapsed % 60).padStart(2, '0')
      helpers.renderEphemeral(() => {
        editor.updateShape({ id: TIMER_ID, type: 'demo-timer', props: { label: `${mm}:${ss}` } })
      })
    }
    raf = requestAnimationFrame(tick)
  }
  raf = requestAnimationFrame(tick)

  // click on the timer toggles it
  const onClick = (info) => {
    if (info.name !== 'pointer_down') return
    const s = timerShape()
    if (!s) return
    const p = editor.inputs.currentPagePoint
    if (p.x >= s.x && p.x <= s.x + s.props.w && p.y >= s.y && p.y <= s.y + s.props.h) {
      editor.updateShape({
        id: TIMER_ID,
        type: 'demo-timer',
        props: s.props.running
          ? { running: 0 }
          : { running: 1, startedAt: Date.now() - (parseElapsed(s.props.label) * 1000) },
      })
    }
  }
  editor.on('event', onClick)

  function parseElapsed(label) {
    const m = /^(\d+):(\d+)$/.exec(label ?? '')
    return m ? Number(m[1]) * 60 + Number(m[2]) : 0
  }

  signal.addEventListener('abort', () => {
    editor.off('event', onClick)
    if (raf) cancelAnimationFrame(raf)
  })
}
