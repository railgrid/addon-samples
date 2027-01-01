import { createApp, h, shallowRef, type App as VueApp } from 'vue'
import App from './App.vue'
import type { StripeOpsContext } from './context'

export class StripeOpsElement extends HTMLElement {
  private app: VueApp | null = null
  private context = shallowRef<StripeOpsContext | null>(null)

  set railgridContext(value: StripeOpsContext | null) {
    this.context.value = value
  }
  get railgridContext(): StripeOpsContext | null {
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
