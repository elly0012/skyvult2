import { X } from 'lucide-react'
import { useEffect, useRef, type ReactNode } from 'react'

/**
 * Bottom sheet on phones, centred dialog on desktop. Built on <dialog>, so focus is trapped,
 * Escape closes it and the page behind is inert. Clicking the backdrop closes it too.
 */
export function Sheet({ open, onClose, title, children }: {
  open: boolean; onClose: () => void; title: string; children: ReactNode
}) {
  const ref = useRef<HTMLDialogElement>(null)

  useEffect(() => {
    const d = ref.current!
    if (typeof d.showModal !== 'function') {
      // Old Safari: no modal dialog API. Show it as a fixed overlay and handle Escape ourselves.
      d.toggleAttribute('open', open)
      d.classList.add('sheet--fallback')
      if (!open) return
      const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose() }
      document.addEventListener('keydown', onKey)
      return () => document.removeEventListener('keydown', onKey)
    }
    if (open && !d.open) d.showModal()
    if (!open && d.open) d.close()
  }, [open]) // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <dialog
      ref={ref}
      className="sheet"
      aria-label={title}
      onClose={onClose}
      onCancel={e => { e.preventDefault(); onClose() }}
      onClick={e => { if (e.target === ref.current) onClose() }}
    >
      <div className="sheet__body">
        <header className="sheet__head">
          <h2>{title}</h2>
          <button className="icon-btn" onClick={onClose} aria-label="Close"><X size={18} /></button>
        </header>
        {open && children}
      </div>
    </dialog>
  )
}
