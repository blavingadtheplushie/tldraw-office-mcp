import { DemoCounterUtil, DemoTimerUtil } from './demo-shapes.js'

export default function ({ config }) {
  config.shapeUtils.push(DemoCounterUtil, DemoTimerUtil)
  return config
}
