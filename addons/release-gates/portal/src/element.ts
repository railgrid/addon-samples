// The add-on's custom element: a Vue app rendered in the console's light DOM.

import { createApp, h, shallowRef, type App as VueApp } from 'vue'
import App from './App.vue'
import type { ReleaseGatesContext } from './context'

export class ReleaseGatesElement extends HTMLElement {
  private app: VueApp | null = null
  private context = shallowRef<ReleaseGatesContext | null>(null)

  set railgridContext(value: ReleaseGatesContext | null) {
    this.context.value = value
  }
  get railgridContext(): ReleaseGatesContext | null {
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
