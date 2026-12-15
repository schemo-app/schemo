import { t } from '../i18n'

/** The extension's three switches on what it lets through, as the settings pane and the capture sheet list them. */
export const captureRules = () =>
  [
    { key: 'static', title: t('extension.skipStatic'), note: t('extension.skipStaticNote') },
    { key: 'analytics', title: t('extension.skipAnalytics'), note: t('extension.skipAnalyticsNote') },
    { key: 'json', title: t('extension.onlyJson'), note: t('extension.onlyJsonNote') },
  ] as const
