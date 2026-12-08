import http from './http'
//健康检查api

//检查后端连接，返回{status:'ok'}
export async function getHealth() {
    const response = await http.get('/health')

    return response.data
}