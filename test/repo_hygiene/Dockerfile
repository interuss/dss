# Dockerfile for ensuring repo hygiene
#
# `docker build` should be run from this folder

FROM python:3.15.3@sha256:d7b6a37ac99f6b70421289ab39653d5afa3442dbf8da38fe9da1faed005561d8
ADD ./requirements.txt /app/requirements.txt
RUN pip install -r /app/requirements.txt
RUN rm -rf __pycache__
ADD . /app
WORKDIR /app

ENTRYPOINT ["python", "repo_hygiene.py"]
