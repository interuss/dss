# Dockerfile for ensuring repo hygiene
#
# `docker build` should be run from this folder

FROM python:3.15.2@sha256:e4bc83a3314d078d651f06c8440e9a03ba892ee2f6577437f174abd8731fb343
ADD ./requirements.txt /app/requirements.txt
RUN pip install -r /app/requirements.txt
RUN rm -rf __pycache__
ADD . /app
WORKDIR /app

ENTRYPOINT ["python", "repo_hygiene.py"]
