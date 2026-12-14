import { useState } from 'react'
import { Modal } from './Modal'

interface FailureDetailsProps {
  text: string
  onClose: () => void
}

export function FailureDetails({ text, onClose }: FailureDetailsProps) {
  const [copied, setCopied] = useState(false)
  return (
    <Modal
      title="失败详情"
      wide
      onClose={onClose}
      footer={
        <>
          <span className="spacer" />
          <button
            type="button"
            className="btn btn-secondary"
            onClick={() => {
              void navigator.clipboard.writeText(text)
              setCopied(true)
              window.setTimeout(() => setCopied(false), 1500)
            }}
          >
            {copied ? '已复制' : '复制'}
          </button>
          <button type="button" className="btn btn-primary" onClick={onClose}>
            关闭
          </button>
        </>
      }
    >
      <pre className="failure-text">{text}</pre>
    </Modal>
  )
}
