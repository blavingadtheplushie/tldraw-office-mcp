import {
  HTMLContainer,
  Rectangle2d,
  ShapeUtil,
  T,
  useValue,
  useEditor,
} from 'tldraw'
import React from 'react'

const card = (bg, border) => ({
  width: '100%',
  height: '100%',
  display: 'flex',
  flexDirection: 'column',
  alignItems: 'center',
  justifyContent: 'center',
  gap: 6,
  background: bg,
  borderRadius: 14,
  border: `2px solid ${border}`,
  fontFamily: 'sans-serif',
  cursor: 'pointer',
  userSelect: 'none',
})

const bigStyle = { fontSize: 40, fontWeight: 700 }
const smallStyle = { fontSize: 13 }

// getIndicatorPath must return a Path2D (or undefined) — NOT a geometry object.
function roundedRectPath(w, h, r = 14) {
  const p = new Path2D()
  const x = 0
  const y = 0
  p.moveTo(x + r, y)
  p.lineTo(x + w - r, y)
  p.arcTo(x + w, y, x + w, y + r, r)
  p.lineTo(x + w, y + h - r)
  p.arcTo(x + w, y + h, x + w - r, y + h, r)
  p.lineTo(x + r, y + h)
  p.arcTo(x, y + h, x, y + h - r, r)
  p.lineTo(x, y + r)
  p.arcTo(x, y, x + r, y, r)
  p.closePath()
  return p
}

// ---------- interactive counter ----------
class DemoCounterUtil extends ShapeUtil {
  static type = 'demo-counter'
  static props = {
    count: T.number,
    label: T.string,
    w: T.number,
    h: T.number,
  }
  static migrations = {
    sequence: [
      {
        id: 'com.tldraw.shape.demo-counter/1',
        up(props) {
          return { count: 0, label: 'clicks', w: 220, h: 120, ...props }
        },
        down(props) {
          const { count, label, w, h, ...rest } = props
          return rest
        },
      },
    ],
  }

  getDefaultProps() {
    return { count: 0, label: 'clicks', w: 220, h: 120 }
  }

  getGeometry(shape) {
    return new Rectangle2d({ width: shape.props.w, height: shape.props.h, isFilled: true })
  }

  component(shape) {
    const editor = useEditor()
    const dark = useValue('theme', () => editor.user.getIsDarkMode(), [editor])
    const styles = dark
      ? card('#1e293b', '#f59e0b')
      : card('#fef3c7', '#f59e0b')
    return React.createElement(
      HTMLContainer,
      { style: { pointerEvents: 'all' } },
      React.createElement(
        'div',
        {
          style: styles,
          onPointerDown: (e) => {
            e.stopPropagation()
            editor.updateShape({
              id: shape.id,
              type: 'demo-counter',
              props: { count: shape.props.count + 1 },
            })
          },
        },
        React.createElement('div', { style: { ...bigStyle, color: dark ? '#fbbf24' : '#b45309' } }, String(shape.props.count)),
        React.createElement('div', { style: { ...smallStyle, color: dark ? '#fcd34d' : '#92400e' } }, shape.props.label)
      )
    )
  }

  getIndicatorPath(shape) {
    return roundedRectPath(shape.props.w, shape.props.h)
  }
}

// ---------- live timer ----------
class DemoTimerUtil extends ShapeUtil {
  static type = 'demo-timer'
  static props = {
    startedAt: T.number,
    running: T.number,
    label: T.string,
    w: T.number,
    h: T.number,
  }
  static migrations = {
    sequence: [
      {
        id: 'com.tldraw.shape.demo-timer/1',
        up(props) {
          return { startedAt: 0, running: 0, label: '00:00', w: 220, h: 120, ...props }
        },
        down(props) {
          const { startedAt, running, label, w, h, ...rest } = props
          return rest
        },
      },
    ],
  }

  getDefaultProps() {
    return { startedAt: 0, running: 0, label: '00:00', w: 220, h: 120 }
  }

  getGeometry(shape) {
    return new Rectangle2d({ width: shape.props.w, height: shape.props.h, isFilled: true })
  }

  component(shape) {
    const editor = useEditor()
    const dark = useValue('theme', () => editor.user.getIsDarkMode(), [editor])
    const styles = dark
      ? card('#0f172a', '#38bdf8')
      : card('#e0f2fe', '#38bdf8')
    return React.createElement(
      HTMLContainer,
      { style: { pointerEvents: 'all' } },
      React.createElement(
        'div',
        {
          style: styles,
          onPointerDown: (e) => {
            e.stopPropagation()
            const s = editor.getShape(shape.id)
            editor.updateShape({
              id: shape.id,
              type: 'demo-timer',
              props: s.props.running
                ? { running: 0 }
                : { running: 1, startedAt: Date.now() - parseElapsed(s.props.label) * 1000 },
            })
          },
        },
        React.createElement('div', { style: { ...bigStyle, color: dark ? '#38bdf8' : '#0369a1' } }, shape.props.label),
        React.createElement('div', { style: { ...smallStyle, color: dark ? '#7dd3fc' : '#0284c7' } }, shape.props.running ? '⏸ pause' : '▶ start')
      )
    )
  }

  getIndicatorPath(shape) {
    return roundedRectPath(shape.props.w, shape.props.h)
  }
}

function parseElapsed(label) {
  const m = /^(\d+):(\d+)$/.exec(label ?? '')
  return m ? Number(m[1]) * 60 + Number(m[2]) : 0
}

export { DemoCounterUtil, DemoTimerUtil }
