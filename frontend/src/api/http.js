//共用axios实例
import axios from 'axios'

//后面的接口文件都导入它
const http = axios.create({

    //所有相对路径的请求统一添加/api前缀
    baseURL: '/api',

    //请求超过10s就报错
    timeout:10000,
})

export default http