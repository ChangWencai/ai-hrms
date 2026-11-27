import 'vue-router'

declare module 'vue-router' {
  interface RouteMeta {
    public?: boolean
    /** 页面所需能力，路由守卫与菜单共用 */
    capability?: string
    platformOnly?: boolean
    layout?: 'enterprise' | 'self' | 'platform' | 'mobile' | 'auth' | 'blank'
    title?: string
    group?: string
    description?: string
  }
}
