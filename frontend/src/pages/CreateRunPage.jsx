import React, { PureComponent } from 'react'

export default function CreateRunPage() {
    //点击创建任务之后，把表单里面的两个输入读出，接下来准备发给后端
    function handleSubmit(event) {
        //阻止浏览器默认提交
        event.preventDefault()

        //读取整张表单
        const formData = new FormData(event.currentTarget)
        const goal = formData.get('goal').trim()
        const startUrl = formData.get('startUrl').trim()
        
        console.log({ goal, startUrl })
    }

    return (
    <main>
        <h1>创建任务</h1>

        <form onSubmit={handleSubmit}>
            <div>
                {/*表单里面的所有内容都要拦住空值*/}
                <label htmlFor="goal">任务目标</label>
                <textarea name="goal" id="goal" required />
            </div>

            <div>
                <label htmlFor="startUrl">测试页地址</label>
                <input id='startUrl' name='startUrl' type="url" required />
            </div>

            <button type='submit'>创建任务</button>
        </form>
    </main>
)
}
