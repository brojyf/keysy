import type { ComponentProps } from 'react'

const variantClasses = {
  secondary: 'button',
  primary: 'button button-primary',
  danger: 'button button-danger',
  dangerOutline: 'button button-danger-outline',
}

type ButtonProps = Omit<ComponentProps<'button'>, 'className'> & {
  variant?: keyof typeof variantClasses
}

export default function Button({ variant = 'secondary', type = 'button', ...props }: ButtonProps) {
  return <button className={variantClasses[variant]} type={type} {...props} />
}
