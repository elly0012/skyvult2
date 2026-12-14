/**
 * Phone viewport helpers for layouts that must fit the visible screen exactly (chat):
 *  --vvh       the visible height (shrinks when the on-screen keyboard opens, on iOS and Android)
 *  .kb-open    on <html> while a text field has focus on a touch screen: the tab bar steps aside
 */
const root = document.documentElement
const vv = window.visualViewport

function sync() {
  if (vv) root.style.setProperty('--vvh', `${Math.round(vv.height)}px`)
}
if (vv) {
  vv.addEventListener('resize', sync)
  sync()
}

const coarse = matchMedia('(pointer: coarse)')
const typing = (el: Element | null) =>
  !!el && (el instanceof HTMLTextAreaElement || (el instanceof HTMLInputElement && !['checkbox', 'radio', 'range', 'button', 'submit'].includes(el.type)))
document.addEventListener('focusin', e => { if (coarse.matches && typing(e.target as Element)) root.classList.add('kb-open') })
document.addEventListener('focusout', () => {
  // Focus may move straight to another field: check after it settles.
  setTimeout(() => { if (!typing(document.activeElement)) root.classList.remove('kb-open') }, 50)
})
