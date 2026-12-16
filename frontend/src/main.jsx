import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
//为里面的组件提供路由能力，后面才能使用Routes,useNavigate(),useParams()
import {BrowserRouter} from 'react-router-dom'
import './index.css'
import App from './App.jsx'
import { Provider } from 'react-redux'
import { store } from './store'
import {ConfigProvider} from 'antd'

//Ant Design全局主题配置
const theme = {
  token: {
    colorPrimary: '#cf4b08',//主题色
    colorBorder: '#e6dfd6',//边框颜色
    colorText: '#302b27',//文字颜色
    borderRadius: 8,//默认圆角
    frontSize: 14,//默认字号
  }
}

createRoot(document.getElementById('root')).render(
  <StrictMode>
    <Provider store={store}>
      <ConfigProvider theme={theme}>
        <BrowserRouter>
          <App />
        </BrowserRouter>
      </ConfigProvider>
    </Provider>
  </StrictMode>,
)
