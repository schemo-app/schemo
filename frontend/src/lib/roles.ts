import { t, type MessageKey } from '../i18n'

// The workspace roles the cloud ships. Matching by name is safe: these cannot be renamed or deleted,
// and a custom role cannot take their names (unique per scope, case ignored). Members carry only the
// role's name, so the name is all there is to go by. Every other role keeps its own name and description.
const SHIPPED: Record<string, { name: MessageKey; about: MessageKey } | undefined> = {
  Owner: { name: 'roles.shipped.owner', about: 'roles.about.owner' },
  Editor: { name: 'roles.shipped.editor', about: 'roles.about.editor' },
  Viewer: { name: 'roles.shipped.viewer', about: 'roles.about.viewer' },
}

export function roleLabel(name: string): string {
  const shipped = SHIPPED[name]
  return shipped ? t(shipped.name) : name
}

/** What the role lets a person do, in the catalogue's words for a shipped role and the organisation's otherwise. */
export function roleAbout(name: string, description = ''): string {
  const shipped = SHIPPED[name]
  return shipped ? t(shipped.about) : description
}
