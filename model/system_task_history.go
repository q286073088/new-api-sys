package model

// GetChannelNameMap returns id -> name for the given channel ids. It selects
// only identity columns so alert reporting never loads channel credentials.
func GetChannelNameMap(ids []int) (map[int]string, error) {
	names := make(map[int]string, len(ids))
	if len(ids) == 0 {
		return names, nil
	}
	type channelNameRow struct {
		Id   int
		Name string
	}
	for start := 0; start < len(ids); start += 500 {
		end := min(start+500, len(ids))
		var rows []channelNameRow
		if err := DB.Model(&Channel{}).Select("id", "name").Where("id IN ?", ids[start:end]).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			names[row.Id] = row.Name
		}
	}
	return names, nil
}

// DeleteSystemTaskHistoryBefore removes finished runs of one type older than
// cutoff while keeping the newest row, because the scheduler reads it to decide
// when the next run is due.
func DeleteSystemTaskHistoryBefore(taskType string, cutoff int64) (int64, error) {
	var latestID int64
	if err := DB.Model(&SystemTask{}).Where("type = ?", taskType).Select("MAX(id)").Scan(&latestID).Error; err != nil {
		return 0, err
	}
	if latestID == 0 {
		return 0, nil
	}
	result := DB.Where("type = ? AND status IN ? AND updated_at < ? AND id < ?",
		taskType,
		[]SystemTaskStatus{SystemTaskStatusSucceeded, SystemTaskStatusFailed},
		cutoff, latestID,
	).Delete(&SystemTask{})
	return result.RowsAffected, result.Error
}
