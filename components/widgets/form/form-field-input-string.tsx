"use client";

import { FieldValues } from "react-hook-form";
import React from "react";
import {
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from "@/components/shadcn/form";
import { Input } from "@/components/shadcn/input";
import { FormFieldProps } from "@/types/schemas";

export const FormFieldInputString = <T extends FieldValues>({
  control,
  inputType = "text",
  name,
  className,
  label,
  labelClassName,
  ariaLabel,
  placeholder,
  disabled,
}: FormFieldProps<T, string | undefined> & {
  inputType?: "password" | "text";
  label?: React.ReactNode;
  labelClassName?: string;
  ariaLabel?: string;
  disabled?: boolean;
}) => {
  return (
    <FormField
      rules={{ required: true }}
      control={control}
      name={name}
      render={({ field }) => (
        <FormItem className={className}>
          {label && <FormLabel className={labelClassName}>{label}</FormLabel>}
          <FormControl>
            <Input
              placeholder={placeholder || "placeholder..."}
              type={inputType}
              disabled={disabled}
              aria-label={ariaLabel}
              {...field}
            />
          </FormControl>
          <FormMessage />
        </FormItem>
      )}
    />
  );
};
