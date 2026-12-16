import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
//为里面的组件提供路由能力，后面才能使用Routes,useNavigate(),useParams()
import {BrowserRouter} from 'react-router-dom'
import './index.css'
import App from './App.jsx'

createRoot(document.getElementById('root')).render(
  <StrictMode>
    <BrowserRouter>
      <App />
    </BrowserRouter>
  </StrictMode>,
)
