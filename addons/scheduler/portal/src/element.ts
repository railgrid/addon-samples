import { createApp, h, shallowRef, type App as VueApp } from 'vue'
import App from './App.vue'
import type { SchedulerContext } from './context'

export class SchedulerElement extends HTMLElement {
  private app: VueApp | null = null
  private context = shallowRef<SchedulerContext | null>(null)

  set railgridContext(value: SchedulerContext | null) {
    this.context.value = value
  }
  get railgridContext(): SchedulerContext | null {
    return this.context.value
  }

  connectedCallback(): void {
    if (this.app) return
    this.app = createApp({ render: () => h(App, { ctx: this.context.value }) })
    this.app.mount(this)
  }

  disconnectedCallback(): void {
    this.app?.unmount()
    this.app = null
  }
}
