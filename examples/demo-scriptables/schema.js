import { T } from 'tldraw'

export default {
  shapes: {
    'demo-counter': {
      props: {
        count: T.number,
        label: T.string,
        w: T.number,
        h: T.number,
      },
      migrations: {
        sequence: [
          {
            id: 'demo-counter/1',
            up(props) {
              return { count: 0, label: 'clicks', w: 220, h: 120, ...props }
            },
            down(props) {
              const { count, label, w, h, ...rest } = props
              return rest
            },
          },
        ],
      },
    },
    'demo-timer': {
      props: {
        startedAt: T.number,
        running: T.number,
        label: T.string,
        w: T.number,
        h: T.number,
      },
      migrations: {
        sequence: [
          {
            id: 'demo-timer/1',
            up(props) {
              return { startedAt: 0, running: 0, label: 'chrono', w: 220, h: 120, ...props }
            },
            down(props) {
              const { startedAt, running, label, w, h, ...rest } = props
              return rest
            },
          },
        ],
      },
    },
  },
}
