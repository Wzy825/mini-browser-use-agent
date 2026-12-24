import { configureStore } from '@reduxjs/toolkit'
import { setupListeners } from '@reduxjs/toolkit/query'
import { runsApi } from '../api/runsApi'

// 创建全局 Redux Store
export const store = configureStore({

  // 注册 reducer，负责管理状态
  reducer: {
    [runsApi.reducerPath]: runsApi.reducer,
  },

  // 注册中间件，管理请求、缓存、轮询等行为
  middleware: (getDefaultMiddleware) =>
    getDefaultMiddleware().concat(runsApi.middleware),
})

// 让 RTK Query 感知标签页可见性和窗口焦点变化。
setupListeners(store.dispatch)
