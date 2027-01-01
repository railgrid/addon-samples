import { createApp, h, shallowRef, type App as VueApp } from 'vue'
import App from './App.vue'
import type { UptimeContext } from './context'

export class UptimeElement extends HTMLElement {
  private app: VueApp | null = null
  private context = shallowRef<UptimeContext | null>(null)

  set railgridContext(value: UptimeContext | null) {
    this.context.value = value
  }
  get railgridContext(): UptimeContext | null {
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
