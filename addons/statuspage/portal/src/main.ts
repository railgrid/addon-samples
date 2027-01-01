// Entry point loaded by the Console as a single classic <script>.
import { elementTag } from './addon'
import { StatuspageElement } from './element'
import styles from './style.css?raw'

const tag = elementTag(document.currentScript)

if (!customElements.get(tag)) {
  const style = document.createElement('style')
  style.id = `${tag}-css`
  style.textContent = styles
  document.head.appendChild(style)
  customElements.define(tag, class extends StatuspageElement {})
}
