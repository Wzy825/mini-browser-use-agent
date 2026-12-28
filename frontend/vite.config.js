import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// https://vite.dev/config/
export default defineConfig({
  plugins: [react()],

  //开发服务器配置
  server: {
    proxy: {
      // 测评接口保留 /api，普通任务详情仍由下方的通用规则移除前缀。
      '/api/evaluations': {
        target: 'http://127.0.0.1:8080',
        changeOrigin: true,
      },
      '^/api/runs/[^/]+/(timeline|artifacts(/screenshots/[0-9]+|/(files|downloads|recordings)/[^/?]+/[^/?]+)?|replay|evaluation)([?]|$)': {
        target: 'http://127.0.0.1:8080',
        changeOrigin: true,
      },
      // 浏览器接口本身带 /api，保留路径并让 Go 用自己的 Host 生成预览地址。
      '/api/v1/sessions': {
        target: 'http://127.0.0.1:8080',
        changeOrigin: true,
        ws: true,
      },
      // Profile 接口由 Go 直接注册在 /api/v1/profiles，不能移除 /api 前缀。
      '/api/v1/profiles': {
        target: 'http://127.0.0.1:8080',
        changeOrigin: true,
      },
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
