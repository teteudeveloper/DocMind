export function Icon({ name, className = '', label }: { name: string; className?: string; label?: string }) {
  return <i className={`ri-${name} ${className}`} aria-hidden={label ? undefined : true} aria-label={label} />
}
