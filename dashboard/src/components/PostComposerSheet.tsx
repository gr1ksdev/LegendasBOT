import { BottomSheet } from "./BottomSheet";

/* Janela de novo post, aberta pelo botão "+" azul do footer.
 * Por enquanto é só a casca vazia, pronta para montar depois:
 * bottom sheet com 80% da tela no mobile e no PC.
 * Sem autofocus — abrir não puxa o teclado. */

interface Props {
  onClose: () => void;
}

export function PostComposerSheet({ onClose }: Props) {
  return (
    <BottomSheet ariaLabel="Novo post" onClose={onClose}>
      {/* Casca limpa por enquanto — o conteúdo do post entra depois. */}
      <div />
    </BottomSheet>
  );
}
