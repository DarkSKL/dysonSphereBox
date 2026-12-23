package forum

// 文件职责：桥接收集表填报与开关操作。
// 使用：帖子详情；边界：使用当前会话且仅服务端可裁决读写权限。

import (
	api "DysonSphereBox/apiDefinition/forum"
	forumHelper "DysonSphereBox/helper/forum"
)

// SubmitSurveyResponse 职责：提交当前账号的答案；使用：读者在详情中填报；边界：服务端裁决选项、截止时间和更改权限。
func (service *ForumService) SubmitSurveyResponse(input api.SubmitSurveyResponseRequest) (api.PostSurvey, error) {
	call, err := forumHelper.InteractionInput(input.SessionKey, input.SurveyID)
	if err != nil {
		return api.PostSurvey{}, err
	}
	if len(input.Choices) == 0 {
		return api.PostSurvey{}, forumHelper.InvalidInput("至少选择一项答案")
	}
	call.Payload = map[string][]string{"choices": input.Choices}
	result, err := forumHelper.DoJSON[api.PostSurvey](service.callerContext(), api.SubmitSurveyResponseAPI, call)
	if err == nil {
		forumHelper.RecordAction("submitSurveyResponse", "提交收集表答案", "论坛服务确认答案已提交", map[string]interface{}{
			"surveyId": input.SurveyID,
		})
	}
	return result, err
}

// SetSurveyState 职责：关闭或重开收集表；使用：作者在详情调整开关；边界：下架状态及作者权限由服务端处理。
func (service *ForumService) SetSurveyState(input api.SetSurveyStateRequest) (api.PostSurvey, error) {
	call, err := forumHelper.InteractionInput(input.SessionKey, input.SurveyID)
	if err != nil {
		return api.PostSurvey{}, err
	}
	if input.State != "visible" && input.State != "closed" {
		return api.PostSurvey{}, forumHelper.InvalidInput("无效的收集表状态")
	}
	call.Payload = map[string]string{"state": input.State}
	result, err := forumHelper.DoJSON[api.PostSurvey](service.callerContext(), api.SetSurveyStateAPI, call)
	if err == nil {
		forumHelper.RecordAction("setSurveyState", "更新收集表状态", "论坛服务确认收集表状态已更新", map[string]interface{}{
			"surveyId": input.SurveyID, "state": result.State,
		})
	}
	return result, err
}
