//共用axios实例
import axios from 'axios'

//后面的接口文件都导入它
const http = axios.create({
    //请求超过10s就报错
    timeout:10000,
})

export default http