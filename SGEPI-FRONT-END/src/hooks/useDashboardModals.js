import { useState } from "react";

export function useDashboardModals() {
  const [modalAberto, setModalAberto] =
    useState(null);

  const [
    detalheCardAberto,
    setDetalheCardAberto,
  ] = useState(null);

  const abrirModal = (modal) => {
    setModalAberto(modal);
  };

  const fecharModal = () => {
    setModalAberto(null);
  };

  const abrirDetalhes = (card) => {
    // o histórico de entregas é grande demais para a janela: abre a tela de Entregas (paginada no back)
    if (card === "entregas") {
      window.location.hash = "#/Entregas";
      return;
    }
    setDetalheCardAberto(card);
  };

  const fecharDetalhes = () => {
    setDetalheCardAberto(null);
  };

  return {
    modalAberto,
    detalheCardAberto,
    abrirModal,
    fecharModal,
    abrirDetalhes,
    fecharDetalhes,
  };
}