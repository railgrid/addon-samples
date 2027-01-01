// Custom element hosting the forms add-on Vue app in the Console's light DOM.
import { createApp, h, shallowRef, type App as VueApp } from 'vue'
import App from './App.vue'
import type { FormsContext } from './context'

export class FormsElement extends HTMLElement {
  private app: VueApp | null = null
  private context = shallowRef<FormsContext | null>(null)

  set railgridContext(value: FormsContext | null) {
    this.context.value = value
  }
  get railgridContext(): FormsContext | null {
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
