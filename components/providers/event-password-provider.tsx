"use client";

import { createContext, useContext } from "react";

type EventPasswordContextValue = {
  password: string;
  eventId?: string;
};

const defaultValue: EventPasswordContextValue = {
  password: "",
};

const EventPasswordContext =
  createContext<EventPasswordContextValue>(defaultValue);

export const useEventPassword = () => useContext(EventPasswordContext);

export function EventPasswordProvider({
  password,
  eventId,
  children,
}: {
  password: string;
  eventId?: string;
  children: React.ReactNode;
}) {
  return (
    <EventPasswordContext.Provider value={{ password, eventId }}>
      {children}
    </EventPasswordContext.Provider>
  );
}
