package channelpost

import "testing"

func TestComputePermissions(t *testing.T) {
	ch := &Channel{
		MessagePermissions: &MessagePermissions{
			Message: false, LinkPreview: false, Reactions: false, Photo: true,
		},
		ButtonPermissions: &ButtonPermissions{
			Message: false, Photo: true,
		},
	}

	text := ComputePermissions(ch, MessageTypeText)
	if text.CanEdit || text.CanUseLinkPreview || text.CanAddReactions || text.CanAddButtons {
		t.Errorf("texto: esperava tudo negado, obteve %+v", text)
	}

	photo := ComputePermissions(ch, MessageTypePhoto)
	if !photo.CanEdit || !photo.CanAddButtons {
		t.Errorf("foto: esperava permitido, obteve %+v", photo)
	}

	if got := ComputePermissions(nil, MessageTypeText); got.CanEdit {
		t.Error("canal nulo deveria negar edição")
	}
}
