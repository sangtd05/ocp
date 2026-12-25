import { AppWrapperRoute, defineWebApplication } from '@opencloud-eu/web-pkg'
import type { ApplicationInformation, AppMenuItemExtension, Extension } from '@opencloud-eu/web-pkg'
import { urlJoin } from '@opencloud-eu/web-client'
import { computed } from 'vue'
import type { RouteRecordRaw } from 'vue-router'
import App from './App.vue'
import Manager from './Manager.vue'
import ocpIcon from './assets/ocp-icon.svg?url'

const applicationId = 'ocp'
const APP_ICON = { src: ocpIcon }
const APP_COLOR = '#0b5fff'

const appFiles: Record<string, string[]> = {
  wordcraft: ['docx', 'doc', 'odt', 'rtf'],
  gridcraft: ['xlsx', 'xls', 'ods', 'csv', 'tsv'],
  deckcraft: ['pptx', 'ppt', 'potx', 'ppsx'],
  pdfcraft: ['pdf'],
  drawio: ['drawio'],
  excalidraw: ['excalidraw']
}

const defaultHandled = new Set(['docx', 'doc', 'odt', 'rtf', 'xlsx', 'xls', 'ods', 'csv', 'tsv', 'pptx', 'ppt', 'potx', 'ppsx', 'drawio', 'excalidraw'])

const newFileMenus: Record<string, { menuTitle: string; defaultName: string }> = {
  docx: { menuTitle: 'Word document', defaultName: 'New document' },
  xlsx: { menuTitle: 'Spreadsheet', defaultName: 'New spreadsheet' },
  pptx: { menuTitle: 'Presentation', defaultName: 'New presentation' },
  drawio: { menuTitle: 'diagram', defaultName: 'New diagram' },
  excalidraw: { menuTitle: 'Excalidraw drawing', defaultName: 'New drawing' }
}

export default defineWebApplication({
  setup() {
    const routes: RouteRecordRaw[] = [
      {
        name: 'ocp-manage',
        path: '/manage',
        component: Manager,
        meta: {
          authContext: 'user',
          title: 'OCP apps'
        }
      },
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

    const extensions = computed<Extension[]>(() => {
      const menuItems: AppMenuItemExtension[] = [
        {
          id: `app.${applicationId}.menuItem`,
          type: 'appMenuItem',
          label: () => 'OCP',
          color: APP_COLOR,
          icon: APP_ICON,
          path: urlJoin(applicationId, 'manage'),
          priority: 20
        }
      ]
      return [...menuItems]
    })

    const appInfo: ApplicationInformation = {
      id: applicationId,
      name: 'OCP',
      icon: APP_ICON,
      color: APP_COLOR,
      extensions: Object.values(appFiles)
        .flat()
        .map((extension) => {
          const menu = newFileMenus[extension]
          return {
            extension,
            routeName: applicationId,
            hasPriority: defaultHandled.has(extension),
            ...(menu
              ? {
                  newFileMenu: {
                    menuTitle: () => menu.menuTitle,
                    defaultName: () => menu.defaultName
                  }
                }
              : {})
          }
        })
    }

    return {
      appInfo,
      routes,
      extensions
    }
  }
})
