// The entry the console loads as a single <script>. Its side effect defines
// the add-on's custom element and injects the add-on stylesheet.

import { elementTag } from './addon'
import { RailframeElement } from './element'
import styles from './style.css?raw'

// Read while the script runs: document.currentScript is null afterwards.
const tag = elementTag(document.currentScript)

if (!customElements.get(tag)) {
  const style = document.createElement('style')
  style.id = `${tag}-css`
  style.textContent = styles
  document.head.appendChild(style)
  customElements.define(tag, class extends RailframeElement {})
}
