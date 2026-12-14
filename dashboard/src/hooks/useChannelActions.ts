import { useCallback, Dispatch, SetStateAction } from 'react';
import { DashboardData, Button } from '../types';
import {
  fetchDashboardData,
  updateMessagePermission, updateButtonsPermission,
  createButton, deleteButton, updateButton, updateLayoutButtons,
  updateDefaultCaption, updateNewPackCaption, updateReactions,
  updateReactionPosition, updateDynamicLinks,
} from '../api';

const permLabels: Record<string, string> = {
  message: 'Mensagem', audio: 'Áudio', video: 'Vídeo',
  photo: 'Foto', document: 'Arquivo', sticker: 'Sticker', gif: 'GIF', linkPreview: 'Link Preview',
  reactions: 'Reações',
};

interface UseChannelActionsParams {
  data: DashboardData | null;
  setData: Dispatch<SetStateAction<DashboardData | null>>;
  toast: (message: string, type?: 'success' | 'info' | 'error') => void;
  channelId: string | null;
}

export function useChannelActions({ data, setData, toast, channelId }: UseChannelActionsParams) {
  const handleMsgPerm = useCallback(async (field: string, value: boolean) => {
    if (!data?.channel?.defaultCaption) return;
    const cid = data.channel.id;
    
    setData(p => {
      if (!p?.channel?.defaultCaption) return p;
      return {
        ...p, channel: {
          ...p.channel, defaultCaption: {
            ...p.channel.defaultCaption,
            messagePermission: { ...(p.channel.defaultCaption.messagePermission || {}), [field]: value }
          }
        }
      };
    });

    try {
      const currentPerms = data.channel.defaultCaption.messagePermission || {};
      const newPerms = { ...currentPerms, [field]: value };
      await updateMessagePermission(cid, newPerms);
      toast(`${permLabels[field] || field} ${value ? 'ativado' : 'desativado'}`, value ? 'success' : 'info');
    } catch {
      setData(data); 
      toast(`Erro ao atualizar permissão`, 'error');
    }
  }, [toast, data]);

  const handleBtnPerm = useCallback(async (field: string, value: boolean) => {
    if (!data?.channel?.defaultCaption) return;
    const cid = data.channel.id;

    setData(p => {
      if (!p?.channel?.defaultCaption) return p;
      return {
        ...p, channel: {
          ...p.channel, defaultCaption: {
            ...p.channel.defaultCaption,
            buttonsPermission: { ...(p.channel.defaultCaption.buttonsPermission || {}), [field]: value }
          }
        }
      };
    });

    try {
      const currentPerms = data.channel.defaultCaption.buttonsPermission || {};
      const newPerms = { ...currentPerms, [field]: value };
      await updateButtonsPermission(cid, newPerms);
      toast(`${permLabels[field] || field} ${value ? 'ativado' : 'desativado'}`, value ? 'success' : 'info');
    } catch {
      setData(data);
      toast(`Erro ao atualizar permissão`, 'error');
    }
  }, [toast, data]);

  const handleDynamicLinks = useCallback(async (field: string, value: boolean) => {
    if (!data) return;
    const cid = parseInt(String(channelId), 10);

    const newSettings = {
      dynamicLinks: field === 'dynamicLinks' ? value : data.channel.dynamicLinks,
      dlBotButtons: field === 'dlBotButtons' ? value : data.channel.dlBotButtons,
      dlBotCaptions: field === 'dlBotCaptions' ? value : data.channel.dlBotCaptions,
      dlBotReactions: field === 'dlBotReactions' ? value : data.channel.dlBotReactions,
    };

    setData(p => {
      if (!p) return p;
      return { ...p, channel: { ...p.channel, ...newSettings } };
    });

    try {
      await updateDynamicLinks(cid, newSettings);
      const labels: Record<string, string> = {
        dynamicLinks: 'Links Dinâmicos',
        dlBotButtons: 'Botões do Bot',
        dlBotCaptions: 'Legendas do Bot',
        dlBotReactions: 'Reações do Bot'
      };
      toast(`${labels[field] || field} ${value ? 'ativados' : 'desativados'}`, value ? 'success' : 'info');
    } catch {
      setData(data);
      toast(`Erro ao atualizar configuração`, 'error');
    }
  }, [toast, channelId, data]);

  const handleAddButton = useCallback(async (button: Button) => {
    const cid = parseInt(String(channelId), 10);
    try {
      const resp = await createButton(cid, button);
      const newButtonData = resp?.data || resp?.Data || resp;
      const realId = newButtonData?.buttonId || newButtonData?.ButtonID || newButtonData?.id;

      if (!realId) throw new Error("ID not returned from API");

      const finalButton = { ...button, buttonId: realId };

      let nextButtons: Button[] = [];
      setData(p => {
        if (!p) return p;
        nextButtons = [...p.channel.buttons, finalButton];
        return { ...p, channel: { ...p.channel, buttons: nextButtons } };
      });
      toast(`"${button.nameButton}" adicionado`, 'success');

      if (nextButtons.length > 0) {
        const layout: any[][] = [];
        const maxRow = nextButtons.reduce((max, b) => Math.max(max, b.positionY), 0);
        for (let currentY = 0; currentY <= maxRow; currentY++) {
          const rowButtons = nextButtons
            .filter(b => b.positionY === currentY)
            .sort((a, b) => a.positionX - b.positionX)
            .map(b => ({
              buttonId: b.buttonId,
              nameButton: b.nameButton,
              buttonUrl: b.buttonUrl,
              positionX: b.positionX,
              positionY: b.positionY,
            }));
          layout.push(rowButtons);
        }
        updateLayoutButtons(cid, layout).catch(console.error);
      }
    } catch (err) {
      console.error(err);
      toast(`Erro ao adicionar botão`, 'error');
    }
  }, [toast, channelId]);

  const handleDeleteButton = useCallback(async (buttonId: string) => {
    const cid = parseInt(String(channelId), 10);
    try {
      await deleteButton(cid, buttonId);
      setData(p => {
        if (!p) return p;
        const btn = p.channel.buttons.find(b => b.buttonId === buttonId);
        if (btn) toast(`"${btn.nameButton}" excluído`, 'error');
        return { ...p, channel: { ...p.channel, buttons: p.channel.buttons.filter(b => b.buttonId !== buttonId) } };
      });
    } catch {
      toast(`Erro ao excluir botão`, 'error');
    }
  }, [toast, channelId]);

  const handleEditButton = useCallback(async (buttonId: string, updates: Partial<Button>) => {
    const cid = parseInt(String(channelId), 10);
    try {
      await updateButton(cid, buttonId, updates);
      setData(p => {
        if (!p) return p;
        return {
          ...p, channel: {
            ...p.channel, buttons: p.channel.buttons.map(b =>
              b.buttonId === buttonId ? { ...b, ...updates, updated_at: new Date().toISOString() } : b
            )
          }
        };
      });
      toast('Botão atualizado', 'success');
    } catch {
      toast('Erro ao atualizar botão', 'error');
    }
  }, [toast, channelId]);

  const handleMoveButton = useCallback(async (buttonId: string, x: number, y: number) => {
    const cid = parseInt(String(channelId), 10);
    if (!data) return;

    const updatedButtons = data.channel.buttons.map(b =>
      b.buttonId === buttonId ? { ...b, positionX: x, positionY: y, updated_at: new Date().toISOString() } : b
    );

    const currentReactionPos = data.channel.reactionPosition;
    let desiredReactionPos = currentReactionPos;
    
    const hasConflict = updatedButtons.some(b => b.positionY === currentReactionPos);
    if (hasConflict) {
      const maxBtnY = updatedButtons.reduce((max, b) => Math.max(max, b.positionY), -1);
      desiredReactionPos = maxBtnY + 1;
    }

    try {
      if (desiredReactionPos !== currentReactionPos) {
        await updateReactionPosition(cid, 99);
      }

      const layout: any[][] = [];
      const maxRow = Math.max(...updatedButtons.map(b => b.positionY));
      for (let currentY = 0; currentY <= maxRow; currentY++) {
        const rowButtons = updatedButtons
          .filter(b => b.positionY === currentY)
          .sort((a, b) => a.positionX - b.positionX)
          .map(b => ({
            buttonId: b.buttonId,
            nameButton: b.nameButton,
            buttonUrl: b.buttonUrl,
            positionX: b.positionX,
            positionY: b.positionY,
          }));
        layout.push(rowButtons);
      }

      await updateLayoutButtons(cid, layout);
      
      if (desiredReactionPos !== currentReactionPos) {
        await updateReactionPosition(cid, desiredReactionPos);
      }

      setData(p => {
        if (!p) return p;
        return {
          ...p, channel: {
            ...p.channel, 
            buttons: updatedButtons,
            reactionPosition: desiredReactionPos
          }
        };
      });
      toast('Botão movido com sucesso', 'info');
    } catch (err: any) {
      toast(err.message || 'Erro ao mover botão', 'error');
      fetchDashboardData(String(channelId)).then(setData);
    }
  }, [toast, channelId, data]);

  const handleMoveReactions = useCallback(async (y: number) => {
    const cid = parseInt(String(channelId), 10);
    if (!data) return;

    const conflictingButtons = data.channel.buttons.filter(b => b.positionY === y);
    if (conflictingButtons.length > 0) {
      const names = conflictingButtons.map(b => `"${b.nameButton}"`).join(', ');
      toast(`Não é possível mover: a linha ${y + 1} possui botões (${names})`, 'error');
      return;
    }

    try {
      await updateReactionPosition(cid, y);
      setData(p => {
        if (!p) return p;
        return { ...p, channel: { ...p.channel, reactionPosition: y } };
      });
      toast('Posição das reações atualizada', 'info');
    } catch (err: any) {
      toast(err.message || 'Erro ao mover reações', 'error');
    }
  }, [toast, channelId, data]);

  const handleUpdateCaption = useCallback(async (text: string) => {
    const cid = parseInt(String(channelId), 10);
    try {
      await updateDefaultCaption(cid, text);
      setData(p => {
        if (!p) return p;
        return { ...p, channel: { ...p.channel, defaultCaption: { ...p.channel.defaultCaption, caption: text } } };
      });
      toast('Caption atualizada', 'success');
    } catch {
      toast('Erro ao atualizar caption', 'error');
    }
  }, [toast, channelId]);

  const handleUpdateNewPack = useCallback(async (settings: {
    caption: string;
    messageButtons: boolean;
    stickerButtons: boolean;
    messagePosition: 'above' | 'below';
    replyToSticker: boolean;
  }) => {
    const cid = parseInt(String(channelId), 10);
    try {
      await updateNewPackCaption(cid, {
        newPackCaption: settings.caption,
        newPackMessageButtons: settings.messageButtons,
        newPackStickerButtons: settings.stickerButtons,
        newPackMessagePosition: settings.messagePosition,
        newPackReplyToSticker: settings.replyToSticker,
      });
      setData(p => {
        if (!p) return p;
        return {
          ...p,
          channel: {
            ...p.channel,
            newPackCaption: settings.caption,
            newPackMessageButtons: settings.messageButtons,
            newPackStickerButtons: settings.stickerButtons,
            newPackMessagePosition: settings.messagePosition,
            newPackReplyToSticker: settings.replyToSticker,
          }
        };
      });
      toast('New Pack atualizada', 'success');
    } catch {
      toast('Erro ao atualizar New Pack', 'error');
    }
  }, [toast, channelId]);

  const handleUpdateReactions = useCallback(async (text: string) => {
    const cid = parseInt(String(channelId), 10);
    if (!data) return;

    try {
      await updateReactions(cid, text);
      
      let newPos = data.channel.reactionPosition;
      const hasConflict = data.channel.buttons.some(b => b.positionY === newPos);
      
      if (text.trim() !== '' && (hasConflict || (newPos === 0 && data.channel.buttons.some(b => b.positionY === 0)))) {
        const maxBtnY = data.channel.buttons.reduce((max, b) => Math.max(max, b.positionY), -1);
        newPos = maxBtnY + 1;
        await updateReactionPosition(cid, newPos);
      }

      setData(p => {
        if (!p) return p;
        return { ...p, channel: { ...p.channel, reactions: text, reactionPosition: newPos } };
      });
      toast('Reações atualizadas', 'success');
    } catch (err: any) {
      toast(err.message || 'Erro ao atualizar reações', 'error');
    }
  }, [toast, channelId, data]);

  return {
    handleMsgPerm,
    handleBtnPerm,
    handleDynamicLinks,
    handleAddButton,
    handleDeleteButton,
    handleEditButton,
    handleMoveButton,
    handleMoveReactions,
    handleUpdateCaption,
    handleUpdateNewPack,
    handleUpdateReactions,
  };
}
