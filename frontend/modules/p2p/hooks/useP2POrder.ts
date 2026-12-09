import { useEffect, useState } from 'react';
import { isAxiosError } from 'axios';

import { P2PService } from '../api';
import { P2POrder, OrderStatus } from '../types';
import { P2P_EVENT_TYPES } from '../constants';
import { useWebSocket, WebSocketEvent } from '@/lib/websocket';

export const useP2POrder = (orderId: string) => {
  const [order, setOrder] = useState<P2POrder | null>(null);
  const [isLoading, setIsLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [isForbidden, setIsForbidden] = useState(false);
  const wsManager = useWebSocket();

  useEffect(() => {
    let isMounted = true;

    const fetchOrder = async () => {
      if (!orderId) {
        setIsLoading(false);
        setOrder(null);
        return;
      }

      setIsLoading(true);
      setError(null);
      setIsForbidden(false);

      try {
        const data = await P2PService.getOrderById(orderId);
        if (isMounted) {
          setOrder(data);
        }
      } catch (err) {
        if (isMounted) {
          console.error('Error fetching P2P order:', err);
          setIsForbidden(isAxiosError(err) && err.response?.status === 403);
          setError('Unable to load order details. Please try again later.');
          setOrder(null);
        }
      } finally {
        if (isMounted) {
          setIsLoading(false);
        }
      }
    };

    fetchOrder();

    return () => {
      isMounted = false;
    };
  }, [orderId]);

  // Expose a manual refresh function so callers can re-fetch the order
  const refresh = async () => {
    if (!orderId) return null;
    try {
      const updated = await P2PService.getOrderById(String(orderId));
      setOrder(updated);
      return updated;
    } catch (err) {
      console.error('Error refreshing order:', err);
      return null;
    }
  };

  const updateOrderStatus = async (status: OrderStatus | string, transferCode?: string) => {
    if (!order) return;

    const prevOrder = order;
    try {
      const optimisticUpdate: Partial<P2POrder> = { status: status as OrderStatus };
      if (transferCode) {
        optimisticUpdate.transfer_code = transferCode;
      }
      setOrder({ ...order, ...optimisticUpdate });

      const orderIdStr = String(order.order_id);
      const updated = await P2PService.updateOrderStatus(orderIdStr, status, transferCode);
      if (updated) {
        setOrder(updated);
      }
    } catch (err) {
      setOrder(prevOrder);
      throw err;
    }
  };

  useEffect(() => {
    if (!orderId || !wsManager) return;
    const orderIdStr = String(orderId);
    const refreshOrder = async () => {
      try {
        const updatedOrder = await P2PService.getOrderById(orderIdStr);
        setOrder(updatedOrder);
      } catch (error) {
        console.error('Error refreshing order:', error);
      }
    };

    const handleStatusUpdate = (event: WebSocketEvent) => {
      const payload = event.payload as Record<string, unknown> | undefined;
      const payloadOrderId = (payload?.['order_id'] || payload?.['orderId']) as string | number | undefined;
      const payloadOrderIdStr = payloadOrderId ? String(payloadOrderId) : undefined;

      if (!payloadOrderIdStr || payloadOrderIdStr !== orderIdStr) {
        return;
      }
      if (event.type === P2P_EVENT_TYPES.ORDER_CONFIRMED || event.type === P2P_EVENT_TYPES.ORDER_COMPLETED) {
        refreshOrder();
        return;
      }
    };

    wsManager.on(P2P_EVENT_TYPES.ORDER_CONFIRMED, handleStatusUpdate);
    wsManager.on(P2P_EVENT_TYPES.ORDER_COMPLETED, handleStatusUpdate);

    return () => {
      wsManager.off(P2P_EVENT_TYPES.ORDER_CONFIRMED, handleStatusUpdate);
      wsManager.off(P2P_EVENT_TYPES.ORDER_COMPLETED, handleStatusUpdate);
    };
  }, [orderId, wsManager]);

  return { order, isLoading, error, isForbidden, updateOrderStatus, refresh };
};
