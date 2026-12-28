# Dockerfile for ensuring repo hygiene
#
# `docker build` should be run from this folder

FROM python:3.15.3@sha256:df4a11766eb1fc814c2c6ee97f40f2b1344721187b8ba625cd4339577823c1c3
ADD ./requirements.txt /app/requirements.txt
RUN pip install -r /app/requirements.txt
RUN rm -rf __pycache__
ADD . /app
WORKDIR /app

ENTRYPOINT ["python", "repo_hygiene.py"]
