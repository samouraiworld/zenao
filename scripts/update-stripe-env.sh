#!/bin/sh
# Run from the deployment checkout. No credential is accepted as an argument.
set +vx
exec sh scripts/update-backend-env.sh ZENAO_STRIPE_SECRET_KEY STRIPE_SECRET_KEY
