import { AppWrapperRoute, defineWebApplication } from '@opencloud-eu/web-pkg'
import type { ApplicationInformation } from '@opencloud-eu/web-pkg'
import type { RouteRecordRaw } from 'vue-router'
import App from './App.vue'

const applicationId = 'ocp'

const appFiles: Record<string, string[]> = {
  wordcraft: ['docx', 'doc', 'odt', 'rtf'],
  gridcraft: ['xlsx', 'xls', 'ods', 'csv', 'tsv'],
  deckcraft: ['pptx', 'ppt', 'potx', 'ppsx'],
  pdfcraft: ['pdf']
}

const defaultHandled = new Set(['docx', 'doc', 'odt', 'rtf', 'xlsx', 'xls', 'ods', 'csv', 'tsv', 'pptx', 'ppt', 'potx', 'ppsx'])

export default defineWebApplication({
  setup() {
    const routes: RouteRecordRaw[] = [
      {
        name: applicationId,
        path: '/:driveAliasAndItem(.*)?',
        component: AppWrapperRoute(App, { applicationId }),
        meta: {
          authContext: 'hybrid',
          title: 'OCP',
          patchCleanPath: true
        }
      }
    ]

    const appInfo: ApplicationInformation = {
      id: applicationId,
      name: 'OCP',
      icon: 'folder-2',
      color: '#0b5fff',
      extensions: Object.values(appFiles)
        .flat()
        .map((extension) => ({
          extension,
          routeName: applicationId,
          hasPriority: defaultHandled.has(extension)
        }))
    }

    return {
      appInfo,
      routes
    }
  }
})
