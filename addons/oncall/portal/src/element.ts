import { createApp, h, shallowRef, type App as VueApp } from 'vue'
import App from './App.vue'
import type { OnCallContext } from './context'

export class OnCallElement extends HTMLElement {
  private app: VueApp | null = null
  private context = shallowRef<OnCallContext | null>(null)

  set railgridContext(value: OnCallContext | null) {
    this.context.value = value
  }
  get railgridContext(): OnCallContext | null {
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
