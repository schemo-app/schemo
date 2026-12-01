import { t, type MessageKey } from '../i18n'

// The roles every workspace ships with; a custom role keeps the name it was given.
const SHIPPED: Record<string, MessageKey | undefined> = {
  Owner: 'roles.shipped.owner',
  Admin: 'roles.shipped.admin',
  Editor: 'roles.shipped.editor',
  Viewer: 'roles.shipped.viewer',
}

export function roleLabel(name: string): string {
  const label = SHIPPED[name]
  return label ? t(label) : name
}
