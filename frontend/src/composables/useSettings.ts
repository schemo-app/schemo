import { computed, ref, type Ref } from 'vue'
import { useDebounceFn } from '@vueuse/core'
import { Settings as SettingsService } from '../../bindings/schemo/internal/workspace'
import type { ClientCertificate, Settings } from '../../bindings/schemo/internal/domain'
import { callOrToast } from '../lib/calls'
import { DEFAULTS } from '../lib/layout'
import { useSheetNotice } from './useSheetNotice'
import { useChangedEvent } from './useWailsEvent'

/**
 * Changed fields only: objects merge, lists replace, a null shortcut resets (null resets them all).
 * Secrets stay in Go and are never sent back.
 */
export type SettingsPatch = {
  [K in keyof Settings]?: K extends 'shortcuts'
    ? Record<string, string | null> | null
    : Settings[K] extends unknown[]
      ? Settings[K]
      : Settings[K] extends object
        ? Partial<Settings[K]>
        : Settings[K]
}

// Layout drags write after a pause. Until then they are kept on top of what Go answers, so a
// reload in the middle of a drag does not snap the panel back.
const pendingLayout: SettingsPatch = {}

const settings = ref<Settings | null>(null) as Ref<Settings | null>
let firstLoad: Promise<void> | null = null
// A slower earlier answer never replaces a newer one.
let ticket = 0

function adopt(next: Settings): Settings {
  ticket++
  settings.value = { ...next, ...(pendingLayout as Partial<Settings>) }
  return next
}

async function reload(): Promise<void> {
  const mine = ++ticket
  const next = await SettingsService.Get()
  if (mine === ticket) adopt(next)
}

// Another window changed them.
useChangedEvent(['settings'], () => {
  if (settings.value !== null) void reload().catch(() => {})
})

const writeLayout = useDebounceFn(() => {
  const flush = { ...pendingLayout }
  for (const key of Object.keys(pendingLayout)) delete pendingLayout[key as keyof SettingsPatch]
  save(flush).catch(() => {
    // The window keeps the layout it shows; the next change writes again.
  })
}, 400)

/** Reads the settings once; every pane shares the answer. A failed read can be asked for again. */
async function loadSettings(): Promise<void> {
  firstLoad ??= reload().catch((error: unknown) => {
    firstLoad = null
    throw error
  })
  await callOrToast(firstLoad, 'settings.readFailed')
}

/** Saves a change and takes Go's answer. Rejects when Go refuses it. */
async function save(patch: SettingsPatch): Promise<Settings> {
  return adopt(await SettingsService.Save(patch))
}

/** Like `save`, for a change that fails out loud: the window goes on showing what it had. */
async function saveOrToast(patch: SettingsPatch): Promise<Settings | undefined> {
  return await callOrToast(save(patch), 'settings.writeFailed')
}

/**
 * Like `save`, for the settings window: a refusal is said in the window's notice line and the
 * control goes back to what is stored. Answers the saved settings, or nothing when Go refused.
 */
async function write(patch: SettingsPatch): Promise<Settings | undefined> {
  let saved: Settings | undefined
  await useSheetNotice().withNotice(async () => {
    saved = await save(patch)
  })
  return saved
}

/** Panel sizes and visibility: shown at once, written after the drag settles. */
function setLayout(patch: SettingsPatch): void {
  if (settings.value) Object.assign(settings.value, patch)
  Object.assign(pendingLayout, patch)
  void writeLayout()
}

/** Opens the file dialog and trusts the authority in the chosen file. */
async function addRootCertificate(title: string): Promise<Settings> {
  return adopt(await SettingsService.AddRootCertificate(title))
}

/** Adds or changes a client certificate. A null passphrase keeps the saved one. */
async function saveClientCertificate(entry: ClientCertificate, passphrase: string | null = null): Promise<Settings> {
  return adopt(await SettingsService.SaveClientCertificate(entry, passphrase))
}

async function removeClientCertificate(id: string): Promise<Settings> {
  return adopt(await SettingsService.RemoveClientCertificate(id))
}

export function useSettings() {
  return {
    settings,
    loadSettings,
    save,
    saveOrToast,
    write,
    setLayout,
    addRootCertificate,
    saveClientCertificate,
    removeClientCertificate,
    pickClientCertificate: (title: string) => SettingsService.PickClientCertificate(title),
    /** The proxy password itself, for the eye beside the field. */
    revealProxyPassword: () => SettingsService.RevealProxyPassword(),
  }
}

/** One setting as the window shows it: what was stored, or the default until it is read. */
export function useSetting<K extends keyof Settings>(key: K) {
  return computed(() => settings.value?.[key] ?? DEFAULTS[key])
}
