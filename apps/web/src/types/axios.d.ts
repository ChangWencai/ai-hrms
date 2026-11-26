import 'axios'

declare module 'axios' {
  export interface AxiosRequestConfig {
    /** 请求发出时的鉴权代号；用于丢弃企业切换后迟到的旧响应 */
    authEpoch?: number
  }
}
