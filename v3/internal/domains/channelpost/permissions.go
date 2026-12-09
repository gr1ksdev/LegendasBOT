package channelpost

// ComputePermissions calcula o que pode ser editado/enviado para um post,
// dado o tipo de mídia. Função pura: o cache fica na camada que chamar.
func ComputePermissions(ch *Channel, messageType MessageType) *PermissionResult {
	if ch == nil {
		return &PermissionResult{}
	}

	canEdit := true
	useLinkPreview := true
	canAddReactions := true

	if perm := ch.MessagePermissions; perm != nil {
		canAddReactions = perm.Reactions
		switch messageType {
		case MessageTypeText:
			canEdit = perm.Message
			useLinkPreview = perm.LinkPreview
		case MessageTypeAudio:
			canEdit = perm.Audio
		case MessageTypeVideo:
			canEdit = perm.Video
		case MessageTypePhoto:
			canEdit = perm.Photo
		case MessageTypeDocument:
			canEdit = perm.Document
		case MessageTypeSticker:
			canEdit = perm.Sticker
		case MessageTypeAnimation:
			canEdit = perm.GIF
		}
	}

	canAddButtons := true
	if perm := ch.ButtonPermissions; perm != nil {
		switch messageType {
		case MessageTypeText:
			canAddButtons = perm.Message
		case MessageTypeAudio:
			canAddButtons = perm.Audio
		case MessageTypeVideo:
			canAddButtons = perm.Video
		case MessageTypePhoto:
			canAddButtons = perm.Photo
		case MessageTypeDocument:
			canAddButtons = perm.Document
		case MessageTypeSticker:
			canAddButtons = perm.Sticker
		case MessageTypeAnimation:
			canAddButtons = perm.GIF
		}
	}

	return &PermissionResult{
		CanEdit:           canEdit,
		CanAddButtons:     canAddButtons,
		CanAddReactions:   canAddReactions,
		CanUseLinkPreview: useLinkPreview,
	}
}
