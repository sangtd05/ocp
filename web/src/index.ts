import { AppWrapperRoute, defineWebApplication } from '@opencloud-eu/web-pkg'
import type { ApplicationInformation } from '@opencloud-eu/web-pkg'
import type { RouteRecordRaw } from 'vue-router'
import App from './App.vue'
import ocpIcon from './assets/ocp-icon.svg?url'

const applicationId = 'ocp'
const APP_ICON = { src: ocpIcon }
const APP_COLOR = '#0b5fff'

const appFiles: Record<string, string[]> = {
  drawio: ['drawio'],
  excalidraw: ['excalidraw']
}

const defaultHandled = new Set(['drawio', 'excalidraw'])

const newFileMenus: Record<string, { menuTitle: string; defaultName: string }> = {
  drawio: { menuTitle: 'diagram', defaultName: 'New diagram' },
  excalidraw: { menuTitle: 'Excalidraw drawing', defaultName: 'New drawing' }
}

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
      routes
    }
  }
})
