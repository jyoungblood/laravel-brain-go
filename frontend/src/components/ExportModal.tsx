import { useState, useEffect, useRef } from 'react'
import { downloadText } from '../utils/exportUtils'

interface Props {
  mermaidCode: string
  filename: string
  title: string
  onClose: () => void
}

export function ExportModal({ mermaidCode, filename, title, onClose }: Props) {
  const [copied, setCopied] = useState(false)
  const [copyError, setCopyError] = useState<string | null>(null)
  const copyTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const textareaRef = useRef<HTMLTextAreaElement>(null)

  // Close on Escape
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose() }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])

  useEffect(() => () => {
    if (copyTimer.current) clearTimeout(copyTimer.current)
  }, [])

  const handleCopy = async () => {
    if (copyTimer.current) clearTimeout(copyTimer.current)
    setCopied(false)
    setCopyError(null)
    let succeeded = false
    try {
      await navigator.clipboard.writeText(mermaidCode)
      succeeded = true
    } catch {
      textareaRef.current?.select()
      try {
        succeeded = document.execCommand?.('copy') === true
      } catch {
        // Browser policy may also prevent the legacy clipboard fallback.
      }
    }
    if (succeeded) {
      setCopied(true)
      copyTimer.current = setTimeout(() => setCopied(false), 2000)
    } else {
      setCopyError('Copy failed. Select the code below and copy it manually.')
    }
  }

  const handleDownload = () => downloadText(mermaidCode, filename)

  const handleOpenLive = () => {
    // Mermaid Live Editor accepts base64-encoded state
    const state = JSON.stringify({ code: mermaidCode, mermaid: '{}', autoSync: true })
    const encoded = btoa(unescape(encodeURIComponent(state)))
    window.open(`https://mermaid.live/edit#base64:${encoded}`, '_blank')
  }

  return (
    <div className="export-overlay" onClick={(e) => { if (e.target === e.currentTarget) onClose() }}>
      <div className="export-modal">
        {/* Header */}
        <div className="export-modal-header">
          <div className="export-modal-title">
            <span className="export-modal-icon">🗺</span>
            <div>
              <h2>{title}</h2>
              <span className="export-modal-sub">Mermaid Flowchart</span>
            </div>
          </div>
          <button className="export-modal-close" onClick={onClose} title="Close (Esc)">×</button>
        </div>

        {/* Action buttons */}
        <div className="export-modal-actions">
          <button className="export-btn export-btn--primary" onClick={handleCopy}>
            {copied ? '✓ Copied!' : '⎘ Copy Code'}
          </button>
          <button className="export-btn export-btn--secondary" onClick={handleDownload}>
            ↓ Download .mmd
          </button>
          <button className="export-btn export-btn--accent" onClick={handleOpenLive}>
            ↗ Open in Mermaid Live
          </button>
        </div>

        {copyError && <p role="alert">{copyError}</p>}

        {/* Preview hint */}
        <div className="export-modal-hint">
          Paste this code at{' '}
          <a href="https://mermaid.live" target="_blank" rel="noreferrer">mermaid.live</a>
          {' '}to render the diagram, or use any Mermaid-compatible tool.
        </div>

        {/* Code block */}
        <div className="export-code-wrapper">
          <div className="export-code-lang">mermaid</div>
          <textarea
            ref={textareaRef}
            className="export-code"
            value={mermaidCode}
            readOnly
            spellCheck={false}
            onClick={(e) => (e.target as HTMLTextAreaElement).select()}
          />
        </div>

        {/* Stats */}
        <div className="export-modal-stats">
          <span>{mermaidCode.split('\n').length} lines</span>
          <span>{(mermaidCode.length / 1024).toFixed(1)} KB</span>
        </div>
      </div>
    </div>
  )
}
