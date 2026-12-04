export function ProgressBar({ value, label }: { value: number; label: string }) {
  const v = Math.max(0, Math.min(100, value))
  return (
    <div className="bar" role="progressbar" aria-label={label} aria-valuenow={Math.round(v)} aria-valuemin={0} aria-valuemax={100}>
      <span className={v > 90 ? 'danger' : v > 75 ? 'warn' : ''} style={{ width: `${v}%` }} />
    </div>
  )
}
