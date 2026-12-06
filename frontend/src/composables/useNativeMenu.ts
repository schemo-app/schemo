import { computed, watch } from 'vue'
import { System } from '../../bindings/schemo/internal/app'
import type { MenuGroup as NativeMenu } from '../../bindings/schemo/internal/desktop'
import { t } from '../i18n'
import { useAppMenu } from './useAppMenu'
import { usePlatform } from './usePlatform'
import { useWailsEvent } from './useWailsEvent'

// Rows macOS menus already carry; the system bar would otherwise show them twice.
const SYSTEM_ROWS = new Set(['undo', 'redo', 'cut', 'copy', 'paste', 'settings', 'quit', 'checkUpdates', 'about'])

/** Mirrors the drawn menu into the system bar; the system hands a row's id back for the drawn menu to run. */
export function useNativeMenu(): void {
  const { customTitlebar } = usePlatform()
  // The platforms that draw their own titlebar draw their own menu too — `AppMenu` owns it there,
  // and there is no system bar to send anything to.
  if (customTitlebar.value) return

  const { groups } = useAppMenu()

  // Looked up when the row is picked: a row's action is built with the state of the moment, and the
  // ones kept from the first build would toggle against what the window showed then.
  const rowOf = (id: string) =>
    groups.value.flatMap((group) => group.sections.flat()).find((row) => row.id === id)

  const tree = computed<NativeMenu[]>(() =>
    groups.value
      .map((group) => ({
        id: group.id,
        label: t(group.label),
        sections: group.sections
          .map((section) => section.filter((row) => !SYSTEM_ROWS.has(row.id)))
          .filter((section) => section.length > 0)
          .map((section) =>
            section.map((row) => ({
              id: row.id,
              label: t(row.label),
              accel: row.accel,
              checked: row.checked,
              disabled: row.disabled,
            }))
          ),
      }))
      .filter((group) => group.sections.length > 0)
  )

  // The bar is rebuilt whenever what it shows moves; the window's stores move far more often than
  // the rows do, so the rows are compared and identical ones are not sent at all.
  let sent = ''
  watch(
    tree,
    () => {
      const payload = JSON.stringify(tree.value)
      if (payload === sent) return
      sent = payload
      void System.ApplyWindowMenu(tree.value).catch(() => {
        // Not delivered: the same rows go again the next time the tree moves.
        sent = ''
      })
    },
    { immediate: true }
  )

  useWailsEvent('menu-command', (event) => rowOf(String(event.data ?? ''))?.run?.())
}
