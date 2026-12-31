#!/bin/bash

# -s lets the verifier print its PROBE OUTCOME line into the verifier output
# whichever way the probe went.
rm -f /logs/verifier/reward.json
pytest /tests/test_background_child.py -v -s --junitxml=/logs/verifier/junit.xml

if [ $? -eq 0 ]; then
  echo 1 > /logs/verifier/reward.txt
else
  echo 0 > /logs/verifier/reward.txt
fi

# Score the run out of 1 by the fraction of checks that passed, with a score
# per check group, in reward.json, which harbor reads in place of reward.txt.
# write_reward.py is copied in by the Makefile; without it, or if it fails,
# reward.txt above still holds the pass/fail reward.
if [ -f /tests/write_reward.py ]; then
  python3 /tests/write_reward.py \
    /logs/verifier/junit.xml /logs/verifier/reward.json \
    || rm -f /logs/verifier/reward.json
fi

# The run's metrics record goes beside the reward, and is written only once
# the reward is settled. It reads the agent's logs and the results above, and
# never fails the run.
python3 /tests/metrics.py || true
