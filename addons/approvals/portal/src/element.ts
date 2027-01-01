import { createApp, h, shallowRef, type App as VueApp } from 'vue'
import App from './App.vue'
import type { ApprovalsContext } from './context'

export class ApprovalsElement extends HTMLElement {
  private app: VueApp | null = null
  private context = shallowRef<ApprovalsContext | null>(null)

  set railgridContext(value: ApprovalsContext | null) {
    this.context.value = value
  }
  get railgridContext(): ApprovalsContext | null {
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
