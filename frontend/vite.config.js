import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// https://vite.dev/config/
export default defineConfig({
  plugins: [react()],

  //开发服务器配置
  server: {
    proxy: {
      //所有以/api/开头的请求转发给go后端
      '/api/':{
        target: 'http://127.0.0.1:8080',
        //修改请求头中的host
        changeOrigin: true,
        //移除前端加的/api前缀
        rewrite: (path) => path.replace(/^\/api/, ''),
      },
    },
  },
})
